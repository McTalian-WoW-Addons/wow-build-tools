//go:build linux

package fixtures_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v4"
)

// sent is an upload as a distro reads it, with the lists whose order varies
// between runs sorted, and the name of the file it carried.
func sent(t *testing.T, r request, zip []byte) map[string]any {
	t.Helper()
	_, params, err := mime.ParseMediaType(r.header.Get("Content-Type"))
	require.NoError(t, err)
	form, err := multipart.NewReader(bytes.NewReader(r.body), params["boundary"]).ReadForm(1 << 20)
	require.NoError(t, err)

	fields := map[string]any{}
	for name, value := range formFields(t, r) {
		fields[name] = value
		if name == "compatible" {
			versions := strings.Split(value, ",")
			slices.Sort(versions)
			fields[name] = versions
		}
		if name == "metadata" {
			var metadata map[string]any
			require.NoError(t, json.Unmarshal([]byte(value), &metadata))
			for _, list := range metadata {
				if values, ok := list.([]any); ok {
					slices.SortFunc(values, func(a, b any) int {
						x, _ := json.Marshal(a)
						y, _ := json.Marshal(b)
						return bytes.Compare(x, y)
					})
				}
			}
			fields[name] = metadata
		}
	}
	for part, files := range form.File {
		require.Len(t, files, 1)
		file, err := files[0].Open()
		require.NoError(t, err)
		contents, err := io.ReadAll(file)
		require.NoError(t, err)
		assert.True(t, bytes.Equal(zip, contents), "%s is not the packaged zip", part)
		fields[part] = files[0].Filename
	}
	return fields
}

func uploadsSent(t *testing.T, seen []request, zip []byte) map[string]map[string]any {
	t.Helper()
	found := map[string]map[string]any{}
	for _, r := range seen {
		for name, c := range e2eCases() {
			if r.route == c.upload {
				require.NotContains(t, found, name, "one upload per distro")
				found[name] = sent(t, r, zip)
			}
		}
	}
	return found
}

// Packaging with a manifest uploads to no distro, and the uploads from that
// manifest send what a single build sends.
func TestUploadManifestMatchesBuild(t *testing.T) {
	routes := map[string]reply{}
	for _, c := range e2eCases() {
		routes[c.lookup] = reply{200, recorded(t, c.lookupFixture)}
		routes[c.upload] = c.accepted
	}
	fake := newFakeDistros(t, routes)
	c := newConsumer(t, buildWbt(t), fake.env(t))
	for path, contents := range map[string]string{
		"Addon/.pkgmeta": "package-as: Addon\nembedded-libraries: [libstub]\ntools-used: [ace3]\n" +
			"required-dependencies: [needed]\noptional-dependencies: [wanted]\n" +
			"manual-changelog:\n  filename: NOTES.html\n  markup-type: html\n",
		"Addon/NOTES.html": "<p>Fixed a thing</p>\n",
		"Addon/Addon.toc": "## Interface: 120107, 11509\n## Title: Addon\n## Version: @project-version@\n" +
			"## X-Curse-Project-ID: 1853737\n## X-WoWI-ID: 27365\n## X-Wago-ID: aN0ajQ6j\n\nCore.lua\n",
		"Addon/Addon_Mists.toc": "## Interface: 50504\n## Title: Addon\n\nCore.lua\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(c.dir, path), []byte(contents), 0o644))
	}
	c.run("git add -A && git commit -qm 'feat: second' && git tag v1.2.0")

	const build = ".wbt/dist/wow-build-tools build -t ./Addon -r ./.release"
	tokens := []string{"CF_API_KEY=cf", "WOWI_API_TOKEN=wowi", "WAGO_API_TOKEN=wago"}
	zipPath := filepath.Join(c.dir, ".release/Addon-v1.2.0.zip")
	readZip := func() []byte {
		zip, err := os.ReadFile(zipPath)
		require.NoError(t, err)
		return zip
	}

	c.run(build, tokens...)
	single := uploadsSent(t, fake.seen, readZip())
	require.Len(t, single, 3)

	fake.seen = nil
	c.run(build+" --uploadManifest ./.release/upload-manifest.json", tokens...)
	assert.Empty(t, fake.seen, "the package step reaches no distro")
	zip := readZip()

	// A channel job has the package and nothing of the repository.
	pkg := t.TempDir()
	c.run("cp .release/upload-manifest.json .release/Addon-v1.2.0.zip '" + pkg + "'")
	for _, name := range []string{"curse", "wowi", "wago"} {
		c.run("cd /tmp && '"+c.dir+"/.wbt/dist/wow-build-tools' upload "+name+" --manifest '"+pkg+"/upload-manifest.json'", tokens...)
	}
	assert.Equal(t, single, uploadsSent(t, fake.seen, zip))
}

type distroJob struct {
	Needs       string `yaml:"needs"`
	Environment string `yaml:"environment"`
	If          string `yaml:"if"`
	Steps       []struct {
		Env  map[string]string `yaml:"env"`
		With map[string]string `yaml:"with"`
	} `yaml:"steps"`
}

// Each channel job depends on the package alone, gets only its own token, and
// the announcement waits for no channel.
func TestPerChannelJobs(t *testing.T) {
	var workflow struct {
		Jobs map[string]yaml.Node `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal([]byte(readRepoFile(t, ".github/workflows/package-and-distribute.yml")), &workflow))

	for job, want := range map[string]struct{ distro, token string }{
		"curseforge":   {"curse", "CF_API_KEY"},
		"wowinterface": {"wowi", "WOWI_API_TOKEN"},
		"wago":         {"wago", "WAGO_API_TOKEN"},
	} {
		node := workflow.Jobs[job]
		var parsed distroJob
		require.NoError(t, node.Decode(&parsed), job)
		assert.Equal(t, "release", parsed.Needs, job)
		assert.Equal(t, job, parsed.Environment)
		assert.Equal(t, "${{ !inputs.skip-upload && needs.release.outputs."+want.distro+" == 'true' }}", parsed.If, job)
		upload := parsed.Steps[len(parsed.Steps)-1]
		assert.Equal(t, map[string]string{want.token: "${{ secrets." + want.token + " }}"}, upload.Env, job)
		assert.Equal(t, want.distro, upload.With["distro"], job)
	}

	var announce struct {
		Needs string `yaml:"needs"`
	}
	node := workflow.Jobs["announce"]
	require.NoError(t, node.Decode(&announce))
	assert.Equal(t, "release", announce.Needs)
}
