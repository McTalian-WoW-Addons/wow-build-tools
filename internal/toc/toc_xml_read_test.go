package toc

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func readXml(t *testing.T, contents string) []string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "x.xml")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := readFilesFromXmlFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rel := []string{}
	for _, g := range got {
		r, _ := filepath.Rel(dir, g)
		rel = append(rel, r)
	}
	return rel
}

func TestReadFilesFromXmlFile_Forms(t *testing.T) {
	tests := []struct {
		name string
		xml  string
		want []string
	}{
		{"double quotes", `<Script file="a.lua"/>`, []string{"a.lua"}},
		{"single quotes", `<Script file='a.lua'/>`, []string{"a.lua"}},
		{"single quote with double inside", `<Script file='a"b.lua'/>`, []string{`a"b.lua`}},
		{"spaces around equals", `<Script file = "a.lua"/>`, []string{"a.lua"}},
		{"several on one line", `<Ui><Script file="a.lua"/><Script file='b.lua'/><Include file="c.xml"/></Ui>`, []string{"a.lua", "b.lua", "c.xml"}},
		{"several lines", "<Ui>\n<Script file=\"a.lua\"/>\n<Script file=\"b.lua\"/>\n</Ui>", []string{"a.lua", "b.lua"}},
		{"backslash", `<Script file="sub\a.lua"/>`, []string{filepath.Join("sub", "a.lua")}},
		{"commented line", "<!-- <Script file=\"a.lua\"/> -->\n<Script file=\"b.lua\"/>", []string{"b.lua"}},
		{"multi-line comment", "<!--\n<Script file=\"a.lua\"/>\n<Script file='b.lua'/>\n-->\n<Script file=\"c.lua\"/>", []string{"c.lua"}},
		{"code after comment on same line", `<!-- x --><Script file="a.lua"/>`, []string{"a.lua"}},
		{"unterminated comment drops the rest", "<Script file=\"a.lua\"/>\n<!-- <Script file=\"b.lua\"/>", []string{"a.lua"}},
		{"not an attribute named file", `<Script profile="a.lua" my_file="b.lua"/>`, []string{}},
		{"empty value skipped", `<Script file=""/>`, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := readXml(t, tt.xml); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// No input may panic: unquoted, unterminated and truncated attributes are
// ignored.
func TestReadFilesFromXmlFile_MalformedNeverPanics(t *testing.T) {
	for _, in := range []string{
		``, `file=`, `file=a.lua`, `file="`, `file='`, `file="a.lua`, `<Script file=`,
		`<Script file=>`, "file=\"\n", `<!--`, `<!-- file="a.lua"`, "\x00\xff file='", `file=="a.lua"`,
	} {
		readXml(t, in)
	}
}
