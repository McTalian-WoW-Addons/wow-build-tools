package pkg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func readFile(t *testing.T, root, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(root, p string) bool {
	_, err := os.Stat(filepath.Join(root, filepath.FromSlash(p)))
	return err == nil
}

func addonTree() map[string]string {
	return map[string]string{
		"Addon.toc":                            "## Interface: 120000\r\nCore.lua\r\nembeds.xml\r\n#GameTesting/testing.xml\r\nGameTesting/testing.xml\r\n",
		"Core.lua":                             "print('core')\n",
		"embeds.xml":                           "<Ui>\n  <Include file=\"Libs\\LibA\\lib.xml\"/>\n  <Include file=\"Libs\\LibGameTest-1.0\\lib.xml\"/>\n</Ui>\n",
		"GameTesting/testing.xml":              "<Ui>\n  <Script file=\"SmokeTest.lua\"/>\n</Ui>\n",
		"GameTesting/SmokeTest.lua":            strings.Repeat("x", 1000),
		"Libs/LibA/lib.xml":                    "<Ui/>\n",
		"Libs/LibGameTest-1.0/lib.xml":         "<Ui><Script file=\"LibGameTest.lua\"/></Ui>\n",
		"Libs/LibGameTest-1.0/LibGameTest.lua": "x",
		"Features/features.xml":                "<Ui>\n  <Script file=\"A.lua\"/> <Script file=\"..\\GameTesting\\SmokeTest.lua\"/>\n</Ui>\n",
	}
}

func TestApplyIgnoreUnlessRemovesWhenInactive(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, addonTree())
	rules := map[string][]string{"alpha": {"GameTesting", "Libs/LibGameTest-1.0"}}

	res, err := ApplyIgnoreUnless(dir, rules, map[string]bool{"alpha": false})
	if err != nil {
		t.Fatal(err)
	}
	if exists(dir, "GameTesting") || exists(dir, "Libs/LibGameTest-1.0") {
		t.Fatal("ignored paths still present")
	}
	if !exists(dir, "Libs/LibA/lib.xml") || !exists(dir, "Core.lua") {
		t.Fatal("removed too much")
	}
	if len(res) != 1 || res[0].Files != 4 || res[0].Bytes != int64(len(addonTree()["GameTesting/testing.xml"])+1000+len(addonTree()["Libs/LibGameTest-1.0/lib.xml"])+1) {
		t.Errorf("result: %+v", res)
	}

	toc := readFile(t, dir, "Addon.toc")
	if strings.Contains(toc, "\r\nGameTesting/testing.xml") || !strings.Contains(toc, "#GameTesting/testing.xml\r\n") || !strings.Contains(toc, "Core.lua\r\n") {
		t.Errorf("toc:\n%q", toc)
	}
	embeds := readFile(t, dir, "embeds.xml")
	if strings.Contains(embeds, "LibGameTest") || !strings.Contains(embeds, "LibA") {
		t.Errorf("embeds:\n%s", embeds)
	}
	features := readFile(t, dir, "Features/features.xml")
	if strings.Contains(features, "SmokeTest") || !strings.Contains(features, `<Script file="A.lua"/>`) {
		t.Errorf("features:\n%s", features)
	}
	if got := len(res[0].UpdatedFiles); got != 3 {
		t.Errorf("updated files: %v", res[0].UpdatedFiles)
	}
}

func TestApplyIgnoreUnlessKeepsWhenActive(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, addonTree())
	res, err := ApplyIgnoreUnless(dir, map[string][]string{"alpha": {"GameTesting"}}, map[string]bool{"alpha": true})
	if err != nil || len(res) != 0 {
		t.Fatalf("%v %v", res, err)
	}
	if !exists(dir, "GameTesting/SmokeTest.lua") || readFile(t, dir, "Addon.toc") != addonTree()["Addon.toc"] {
		t.Error("active build type must leave the package alone")
	}
}

func TestApplyIgnoreUnlessGlobAndCaseInsensitiveRefs(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"Addon.toc":      "Core.lua\ntests\\One.lua\nTESTS/Two.lua\n",
		"Core.lua":       "",
		"tests/One.lua":  "1",
		"tests/Two.lua":  "2",
		"tests/keep.txt": "k",
	})
	if _, err := ApplyIgnoreUnless(dir, map[string][]string{"debug": {"tests/*.lua"}}, nil); err != nil {
		t.Fatal(err)
	}
	if exists(dir, "tests/One.lua") || !exists(dir, "tests/keep.txt") {
		t.Error("glob removal wrong")
	}
	if got := readFile(t, dir, "Addon.toc"); got != "Core.lua\n" {
		t.Errorf("toc: %q", got)
	}
}

func TestApplyIgnoreUnlessValidation(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, addonTree())
	for name, rules := range map[string]map[string][]string{
		"unknown type": {"release": {"GameTesting"}},
		"escape":       {"alpha": {"../outside"}},
		"absolute":     {"alpha": {"/etc"}},
		"root":         {"alpha": {"."}},
	} {
		if _, err := ApplyIgnoreUnless(dir, rules, nil); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	// Validation happens before anything is removed.
	_, _ = ApplyIgnoreUnless(dir, map[string][]string{"alpha": {"GameTesting"}, "bogus": {"x"}}, nil)
	if !exists(dir, "GameTesting") {
		t.Error("removed files despite a validation error")
	}
}
