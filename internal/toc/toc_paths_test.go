package toc

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/cmdargs"
)

// backslashAddon writes an addon whose TOC lists its files with backslashes,
// which WoW accepts.
func backslashAddon(t *testing.T) string {
	t.Helper()
	addonDir := filepath.Join(t.TempDir(), "A")
	files := map[string]string{
		"A.toc":            "## Interface: 110002\n\nlocale\\index.xml\nsrc\\Core.lua\n",
		"locale/index.xml": "<Ui>\n  <Script file=\"enUS.lua\"/>\n</Ui>\n",
		"locale/enUS.lua":  "",
		"src/Core.lua":     "",
	}
	for name, contents := range files {
		path := filepath.Join(addonDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return addonDir
}

func pathsIn(addonDir string, names ...string) []string {
	var paths []string
	for _, name := range names {
		paths = append(paths, filepath.Join(addonDir, filepath.FromSlash(name)))
	}
	return paths
}

func TestRunTocCheck_BackslashTocEntries(t *testing.T) {
	addonDir := backslashAddon(t)

	origTocParams, origTocCheckParams, origRootParams := TocParams, TocCheckParams, cmdargs.RootParams
	defer func() {
		TocParams, TocCheckParams, cmdargs.RootParams = origTocParams, origTocCheckParams, origRootParams
	}()
	TocParams = &TocArgs{AddonDir: addonDir}
	TocCheckParams = &TocCheckArgs{SkipInterfaceCheck: true}
	cmdargs.RootParams = &cmdargs.RootArgs{}

	if err := RunTocCheck(); err != nil {
		t.Errorf("RunTocCheck() = %v, want nil", err)
	}
}

func TestGetIncludedFilesNormalizesSeparators(t *testing.T) {
	addonDir := backslashAddon(t)
	tocFile, err := NewToc(filepath.Join(addonDir, "A.toc"))
	if err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(addonDir, "locale", "enUS.lua")
	all := []string{"locale/index.xml", "locale/enUS.lua", "src/Core.lua"}

	tests := []struct {
		name    string
		ignored []string
		want    []string
	}{
		{"nothing ignored", nil, all},
		{"TOC entry ignored with backslash", []string{`src\Core.lua`}, all[:2]},
		{"TOC entry ignored with slash", []string{"src/Core.lua"}, all[:2]},
		{"TOC XML ignored with slash", []string{"locale/index.xml"}, all[2:]},
		{"XML include ignored with backslash", []string{addonDir + `\locale\enUS.lua`}, []string{all[0], all[2]}},
		{"XML include ignored with native path", []string{nested}, []string{all[0], all[2]}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getIncludedFiles(addonDir, tocFile, tt.ignored)
			if err != nil {
				t.Fatal(err)
			}
			if want := pathsIn(addonDir, tt.want...); !slices.Equal(got, want) {
				t.Errorf("getIncludedFiles() = %q, want %q", got, want)
			}
		})
	}
}

func TestGetTocFileTreeNormalizesSeparators(t *testing.T) {
	addonDir := backslashAddon(t)

	got, err := GetTocFileTree(addonDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := pathsIn(addonDir, "locale/index.xml", "src/Core.lua"); !slices.Equal(got, want) {
		t.Errorf("GetTocFileTree() = %q, want %q", got, want)
	}
}
