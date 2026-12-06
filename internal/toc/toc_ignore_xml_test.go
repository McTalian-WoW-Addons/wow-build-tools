package toc

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/logger"
)

// writeIgnoreFixture writes <root>/Addon/{Addon.toc-less tree}: a TOC entry
// Libs/embeds.xml that includes Libs/Skip.lua and Libs/Keep.lua.
func writeIgnoreFixture(t *testing.T, addonDir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(addonDir, "Libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	xml := "<Ui>\n  <Script file=\"Skip.lua\"/>\n  <Script file=\"Keep.lua\"/>\n</Ui>\n"
	if err := os.WriteFile(filepath.Join(addonDir, "Libs", "embeds.xml"), []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
}

func flattenFor(t *testing.T, addonDir string, ignore []string) []string {
	t.Helper()
	tc := &Toc{Files: []string{"Libs\\embeds.xml", "Core.lua"}}
	tree, err := tc.GetTocEntriesTree(addonDir, ignore, logger.GetSubLog("test"))
	if err != nil {
		t.Fatal(err)
	}
	return tree.FlattenEntries()
}

// An ignore value is addon-relative for TOC entries and XML includes alike,
// whatever --addonDir is and whichever separator the value uses.
func TestGetTocEntriesTree_IgnoreIsAddonRelativeForXmlIncludes(t *testing.T) {
	root := t.TempDir()
	cases := map[string]string{
		"dot":      ".",
		"subdir":   filepath.Join(root, "Addon"),
		"relative": "", // set below via Chdir
	}
	for name, addonDir := range cases {
		for _, ignore := range []string{"Libs/Skip.lua", "Libs\\Skip.lua"} {
			t.Run(name+"/"+ignore, func(t *testing.T) {
				dir := addonDir
				switch name {
				case "dot":
					dir = "."
					t.Chdir(filepath.Join(t.TempDir()))
				case "relative":
					t.Chdir(root)
					dir = "Addon"
				}
				writeIgnoreFixture(t, dir)

				got := flattenFor(t, dir, []string{ignore})
				if slices.ContainsFunc(got, func(p string) bool { return filepath.Base(p) == "Skip.lua" }) {
					t.Errorf("Skip.lua not ignored: %v", got)
				}
				if !slices.ContainsFunc(got, func(p string) bool { return filepath.Base(p) == "Keep.lua" }) {
					t.Errorf("Keep.lua missing: %v", got)
				}
			})
		}
	}
}

// The addonDir-prefixed form no longer matches an XML include.
func TestGetTocEntriesTree_PrefixedIgnoreNoLongerMatchesXmlInclude(t *testing.T) {
	root := t.TempDir()
	addonDir := filepath.Join(root, "Addon")
	writeIgnoreFixture(t, addonDir)

	got := flattenFor(t, addonDir, []string{filepath.Join(addonDir, "Libs", "Skip.lua")})
	if !slices.ContainsFunc(got, func(p string) bool { return filepath.Base(p) == "Skip.lua" }) {
		t.Errorf("prefixed ignore unexpectedly matched: %v", got)
	}
}
