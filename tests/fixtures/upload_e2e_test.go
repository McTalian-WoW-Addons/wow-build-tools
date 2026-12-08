//go:build linux

package fixtures_test

import (
	"bufio"
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type request struct {
	route  string
	query  url.Values
	header http.Header
	body   []byte
}

type reply struct {
	status int
	body   string
}

// fakeDistros is an HTTPS proxy that forwards nothing: it ends every TLS
// connection itself, with certificates only the process under test trusts.
type fakeDistros struct {
	ca     *x509.Certificate
	key    *ecdsa.PrivateKey
	routes map[string]reply
	// fallback, when set, answers what routes does not.
	fallback func(request) reply

	mu   sync.Mutex
	seen []request
}

func certificate(t *testing.T, template, parent *x509.Certificate, key, signer *ecdsa.PrivateKey) []byte {
	t.Helper()
	template.NotBefore = time.Now().Add(-time.Hour)
	template.NotAfter = time.Now().Add(time.Hour)
	der, err := x509.CreateCertificate(rand.Reader, template, parent, &key.PublicKey, signer)
	require.NoError(t, err)
	return der
}

func newFakeDistros(t *testing.T, routes map[string]reply) *fakeDistros {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "fake distros"},
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	ca, err := x509.ParseCertificate(certificate(t, template, template, key, key))
	require.NoError(t, err)
	return &fakeDistros{ca: ca, key: key, routes: routes}
}

func (f *fakeDistros) leaf(t *testing.T, host string) *tls.Certificate {
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: []string{host},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	return &tls.Certificate{Certificate: [][]byte{certificate(t, template, f.ca, f.key, f.key)}, PrivateKey: f.key}
}

func (f *fakeDistros) record(r request) reply {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, r)
	if answer, ok := f.routes[r.route]; ok {
		return answer
	}
	if f.fallback != nil {
		return f.fallback(r)
	}
	return reply{status: http.StatusForbidden}
}

func (f *fakeDistros) serve(t *testing.T, conn net.Conn) {
	secure := tls.Server(conn, &tls.Config{GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		return f.leaf(t, hello.ServerName), nil
	}})
	defer func() { _ = secure.Close() }()
	in, err := http.ReadRequest(bufio.NewReader(secure))
	if err != nil {
		return
	}
	body, err := io.ReadAll(in.Body)
	if err != nil {
		return
	}
	answer := f.record(request{route: in.Method + " https://" + in.Host + in.URL.Path, query: in.URL.Query(), header: in.Header, body: body})
	out := http.Response{
		StatusCode: answer.status, ProtoMajor: 1, ProtoMinor: 1, Close: true,
		ContentLength: int64(len(answer.body)), Body: io.NopCloser(strings.NewReader(answer.body)),
	}
	_ = out.Write(secure)
}

// env starts the proxy and returns what points a process at it.
func (f *fakeDistros) env(t *testing.T) map[string]string {
	t.Helper()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		if _, err = conn.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err == nil {
			f.serve(t, conn)
		}
	}))
	t.Cleanup(proxy.Close)

	roots := filepath.Join(t.TempDir(), "roots.pem")
	require.NoError(t, os.WriteFile(roots, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.ca.Raw}), 0o644))
	return map[string]string{"HTTPS_PROXY": proxy.URL, "HTTP_PROXY": proxy.URL, "SSL_CERT_FILE": roots, "SSL_CERT_DIR": t.TempDir()}
}

func recorded(t *testing.T, path string) string {
	t.Helper()
	return readRepoFile(t, "internal/upload/testdata/"+path)
}

type e2eCase struct {
	lookup, upload string
	lookupFixture  string
	accepted       reply
}

func e2eCases() map[string]e2eCase {
	return map[string]e2eCase{
		"curse": {
			"GET https://wow.curseforge.com/api/game/wow/versions",
			"POST https://wow.curseforge.com/api/projects/1853737/upload-file",
			"curseforge/game_versions.json", reply{200, `{"id":1}`},
		},
		"wago": {
			"GET https://addons.wago.io/api/data/game",
			"POST https://addons.wago.io/api/projects/aN0ajQ6j/version",
			"wago/game_data.json", reply{status: 200},
		},
		"wowi": {
			"GET https://api.wowinterface.com/addons/compatible.json",
			"POST https://api.wowinterface.com/addons/update",
			"wowinterface/compatible.json", reply{status: 202},
		},
	}
}

func buildWbt(t *testing.T) string {
	t.Helper()
	wbt := filepath.Join(t.TempDir(), "wbt")
	cmd := exec.Command("go", "build", "-o", wbt, ".")
	cmd.Dir = repoRoot
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return wbt
}

func formFields(t *testing.T, r request) map[string]string {
	t.Helper()
	_, params, err := mime.ParseMediaType(r.header.Get("Content-Type"))
	require.NoError(t, err)
	form, err := multipart.NewReader(bytes.NewReader(r.body), params["boundary"]).ReadForm(1 << 20)
	require.NoError(t, err)
	fields := map[string]string{}
	for name, values := range form.Value {
		fields[name] = values[0]
	}
	return fields
}

func assertAlpha(t *testing.T, name string, upload request) {
	t.Helper()
	fields := formFields(t, upload)
	if name == "wowi" {
		assert.Equal(t, "27365", fields["id"])
		assert.Equal(t, "alpha-0123456-7.2", fields["version"])
		assert.Equal(t, "No", fields["archive"])
		assert.ElementsMatch(t, []string{"12.1.5", "12.1.7", "1.15.9", "2.5.6", "5.5.4"}, strings.Split(fields["compatible"], ","))
		return
	}
	var metadata map[string]any
	require.NoError(t, json.Unmarshal([]byte(fields["metadata"]), &metadata))
	kind := map[string]string{"curse": "releaseType", "wago": "stability"}[name]
	assert.Equal(t, "alpha", metadata[kind])
}

// The real binary, run by the script as the workflow runs it, reaches only the
// test project of its distro.
func TestUploadScriptWithRealWbt(t *testing.T) {
	wbt := buildWbt(t)
	for _, d := range distros {
		t.Run(d.name, func(t *testing.T) {
			c := e2eCases()[d.name]
			fake := newFakeDistros(t, map[string]reply{
				c.lookup: {200, recorded(t, c.lookupFixture)},
				c.upload: c.accepted,
			})
			out, err := scriptRun{distro: d, wbt: wbt, env: fake.env(t)}.run(t)

			require.NoError(t, err, out)
			require.Len(t, fake.seen, 2, out)
			assert.Equal(t, c.lookup, fake.seen[0].route)
			assert.Equal(t, c.upload, fake.seen[1].route)
			assertAlpha(t, d.name, fake.seen[1])
		})
	}
}

func TestRejectedUploadFailsTheScript(t *testing.T) {
	wbt := buildWbt(t)
	for _, d := range distros {
		c := e2eCases()[d.name]
		fake := newFakeDistros(t, map[string]reply{c.lookup: {200, recorded(t, c.lookupFixture)}})
		out, err := scriptRun{distro: d, wbt: wbt, env: fake.env(t)}.run(t)

		assert.Error(t, err, "%s: %s", d.name, out)
		assert.Len(t, fake.seen, 2, "%s: a 403 is not retried", d.name)
	}
}
