package upload

// Contract tests for the upload clients. Each test drives a client against an
// httptest server that replays the responses in testdata/, then asserts on
// what the client sent. See testdata/README.md for where each response came
// from and how to re-record it.

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/toc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const originalURLHeader = "X-Replay-Original-Url"

const (
	zipContent       = "PK\x03\x04 not really a zip"
	changelogContent = "## Changes\n\n- Fixed a thing\n"
)

type reply struct {
	status int
	body   string
}

type recordedRequest struct {
	method string
	url    string
	header http.Header
	body   []byte
}

// replayServer answers requests for the real upstream URLs with canned
// replies. Routes are keyed "METHOD https://host/path". A route's replies are
// served in order and the last one repeats.
type replayServer struct {
	mu       sync.Mutex
	routes   map[string][]reply
	requests []recordedRequest
}

func (s *replayServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusTeapot)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	original := r.Header.Get(originalURLHeader)
	header := r.Header.Clone()
	header.Del(originalURLHeader)
	s.requests = append(s.requests, recordedRequest{method: r.Method, url: original, header: header, body: body})

	key := r.Method + " " + original
	replies := s.routes[key]
	if len(replies) == 0 {
		w.WriteHeader(http.StatusTeapot)
		return
	}
	if len(replies) > 1 {
		s.routes[key] = replies[1:]
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(replies[0].status)
	_, _ = io.WriteString(w, replies[0].body)
}

func (s *replayServer) calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	calls := make([]string, len(s.requests))
	for i, r := range s.requests {
		calls[i] = r.method + " " + r.url
	}
	return calls
}

func (s *replayServer) request(t *testing.T, i int) recordedRequest {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	require.Greater(t, len(s.requests), i, "request %d was never sent", i)
	return s.requests[i]
}

type redirectTransport struct {
	target *url.URL
	next   http.RoundTripper
}

func (rt redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set(originalURLHeader, req.URL.String())
	clone.URL.Scheme = rt.target.Scheme
	clone.URL.Host = rt.target.Host
	clone.Host = rt.target.Host
	return rt.next.RoundTrip(clone)
}

// newReplayServer starts a replay server and routes every request made through
// http.DefaultTransport to it, so the clients keep their production URLs and
// nothing can reach the network. Tests using it must not run in parallel.
func newReplayServer(t *testing.T, routes map[string][]reply) *replayServer {
	t.Helper()
	replay := &replayServer{routes: routes}
	server := httptest.NewServer(replay)
	target, err := url.Parse(server.URL)
	require.NoError(t, err)

	oldTransport := http.DefaultTransport
	http.DefaultTransport = redirectTransport{target: target, next: server.Client().Transport}
	t.Cleanup(func() {
		http.DefaultTransport = oldTransport
		server.Close()
	})
	return replay
}

func fixture(t *testing.T, status int, name string) reply {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(name)))
	require.NoError(t, err)
	return reply{status: status, body: string(body)}
}

// setUploadInput fills the flags shared by the `upload` subcommands and
// isolates the process-wide game version registry they populate.
func setUploadInput(t *testing.T, releaseType string, interfaces ...int) {
	t.Helper()
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "MyAddon-v1.2.3.zip")
	require.NoError(t, os.WriteFile(zipPath, []byte(zipContent), 0o600))
	changelogPath := filepath.Join(dir, "CHANGELOG.md")
	require.NoError(t, os.WriteFile(changelogPath, []byte(changelogContent), 0o600))

	oldParams := *UploadParams
	*UploadParams = UploadArgs{
		Input:             zipPath,
		Label:             "MyAddon v1.2.3",
		InterfaceVersions: interfaces,
		Changelog:         changelogPath,
		ReleaseType:       releaseType,
	}
	toc.ResetGameVersions()
	t.Cleanup(func() {
		*UploadParams = oldParams
		toc.ResetGameVersions()
	})
}

type formFile struct {
	field    string
	filename string
	content  string
}

type form struct {
	fields map[string]string
	files  []formFile
}

func parseForm(t *testing.T, req recordedRequest) form {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(req.header.Get("Content-Type"))
	require.NoError(t, err)
	require.Equal(t, "multipart/form-data", mediaType)

	parsed := form{fields: map[string]string{}}
	reader := multipart.NewReader(bytes.NewReader(req.body), params["boundary"])
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			return parsed
		}
		require.NoError(t, err)
		parsed.add(t, part)
	}
}

func (f *form) add(t *testing.T, part *multipart.Part) {
	t.Helper()
	content, err := io.ReadAll(part)
	require.NoError(t, err)
	if part.FileName() != "" {
		f.files = append(f.files, formFile{field: part.FormName(), filename: part.FileName(), content: string(content)})
		return
	}
	require.NotContains(t, f.fields, part.FormName(), "duplicate form field")
	f.fields[part.FormName()] = string(content)
}

func zipPart(field string) []formFile {
	return []formFile{{field: field, filename: "MyAddon-v1.2.3.zip", content: zipContent}}
}

// uploadFailure describes how an upload client should react to a bad reply
// from its upload endpoint.
type uploadFailure struct {
	name     string
	replies  []reply
	attempts int
	wantErr  string // empty means the upload must succeed
}

// uploadFailures covers the retry policy every client shares. errorBody is the
// service's own error response, sent with each failing status.
func uploadFailures(success reply, errorBody string) []uploadFailure {
	fail := func(status int) reply { return reply{status: status, body: errorBody} }
	return []uploadFailure{
		{"400 is terminal", []reply{fail(400)}, 1, "upload failed: 400 Bad Request"},
		{"422 is terminal", []reply{fail(422)}, 1, "upload failed: 422 Unprocessable Entity"},
		{"401 is terminal", []reply{fail(401)}, 1, "upload failed: 401 Unauthorized"},
		{"403 is terminal", []reply{fail(403)}, 1, "upload failed: 403 Forbidden"},
		{"405 is terminal", []reply{fail(405)}, 1, "upload failed: 405 Method Not Allowed"},
		{"415 is terminal", []reply{fail(415)}, 1, "upload failed: 415 Unsupported Media Type"},
		{"500 exhausts attempts", []reply{fail(500)}, 3, "upload failed after 3 attempts: upload failed with status code 500"},
		{"503 then success", []reply{fail(503), success}, 2, ""},
		{"error body that is not JSON", []reply{{502, "<html>Bad Gateway</html>"}}, 3, "status code 502"},
		{"truncated JSON error body", []reply{{400, `{"error":`}}, 1, "upload failed: 400 Bad Request"},
		{"success body is not read", []reply{{success.status, `{"id":`}}, 1, ""},
	}
}

func assertUploadOutcome(t *testing.T, replay *replayServer, failure uploadFailure, err error) {
	t.Helper()
	if failure.wantErr == "" {
		assert.NoError(t, err)
	} else {
		assert.ErrorContains(t, err, failure.wantErr)
	}
	// Request 0 is the game version lookup; the rest are upload attempts.
	require.Len(t, replay.calls(), failure.attempts+1)
	first := replay.request(t, 1)
	for i := 2; i <= failure.attempts; i++ {
		retry := replay.request(t, i)
		assert.Equal(t, first.header, retry.header, "retry %d changed headers", i)
		assert.Equal(t, first.body, retry.body, "retry %d changed the body", i)
	}
}

// lookupFailure is a bad reply from a game version endpoint. None of them may
// be followed by an upload.
type lookupFailure struct {
	name    string
	reply   reply
	wantErr string
}

func runLookupFailures(t *testing.T, lookup string, run func() error, failures []lookupFailure) {
	t.Helper()
	for _, failure := range failures {
		t.Run(failure.name, func(t *testing.T) {
			setUploadInput(t, "release", 120107)
			replay := newReplayServer(t, map[string][]reply{lookup: {failure.reply}})

			err := run()

			assert.ErrorContains(t, err, failure.wantErr)
			assert.Equal(t, []string{lookup}, replay.calls())
		})
	}
}
