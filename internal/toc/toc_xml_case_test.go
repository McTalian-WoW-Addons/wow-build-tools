package toc

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/logger"
)

func writeCaseFixture(t *testing.T, ext string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	files := map[string]string{
		"Libs" + ext:   "<Ui>\n  <Script file=\"Inner.lua\"/>\n  <Include file=\"Nested" + ext + "\"/>\n</Ui>\n",
		"Nested" + ext: "<Ui>\n  <Script file=\"Deep.lua\"/>\n</Ui>\n",
	}
	for name, contents := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// An XML file is followed whatever the case of its extension.
func TestGetTocEntriesTree_FollowsXmlInAnyCase(t *testing.T) {
	for _, ext := range []string{".xml", ".XML", ".Xml"} {
		t.Run(ext, func(t *testing.T) {
			dir := writeCaseFixture(t, ext)
			tc := &Toc{Files: []string{"Libs" + ext}}
			tree, err := tc.GetTocEntriesTree(dir, nil, logger.GetSubLog("test"))
			if err != nil {
				t.Fatal(err)
			}
			got := tree.FlattenEntries()
			for _, want := range []string{"Inner.lua", "Nested" + ext, "Deep.lua"} {
				if !slices.Contains(got, filepath.Join(dir, want)) {
					t.Errorf("%s missing from %v", want, got)
				}
			}
		})
	}
}

func TestWalkXmlFile_FollowsXmlInAnyCase(t *testing.T) {
	for _, ext := range []string{".xml", ".XML"} {
		t.Run(ext, func(t *testing.T) {
			dir := writeCaseFixture(t, ext)
			got, err := WalkXmlFile(filepath.Join(dir, "Libs"+ext), logger.GetSubLog("test"))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(got, filepath.Join(dir, "Deep.lua")) {
				t.Errorf("Deep.lua missing from %v", got)
			}
		})
	}
}

// Only the extension decides: a name merely containing ".xml" is a leaf.
func TestIsXmlFile(t *testing.T) {
	for path, want := range map[string]bool{
		"a.xml": true, "a.XML": true, "dir/a.Xml": true,
		"a.lua": false, "a.xml.lua": false, "xml": false, "": false,
	} {
		if got := isXmlFile(path); got != want {
			t.Errorf("isXmlFile(%q) = %v, want %v", path, got, want)
		}
	}
}
