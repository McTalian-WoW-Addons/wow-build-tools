package locale

import (
	"path/filepath"
	"strings"
	"testing"
)

func checkToken(t *testing.T, r testRepo) []string {
	t.Helper()
	problems, err := CheckToken(filepath.Join(r.root, "locale"))
	if err != nil {
		t.Fatal(err)
	}
	return problems
}

func TestCheckTokenAcceptsNewKeysUnderToken(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("1.0.0", old)))
	r.commit("v1.0.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a), reg("1.0.0", old)))
	r.write("locale/deDE.lua", file(reg(TokenRegion, deA), reg("1.0.0")))
	r.commit()
	if p := checkToken(t, r); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}
}

func TestCheckTokenAcceptsReleasedKeysUnderToken(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit("v1.1.0")
	if p := checkToken(t, r); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}
}

func TestCheckTokenAcceptsPlainAndPrefixedRegions(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("v1.1.0", a), reg("1.0.0", old)))
	r.commit("v1.1.0")
	if p := checkToken(t, r); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}
}

func TestCheckTokenRejectsNewKeysOutsideToken(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("1.0.0", old)))
	r.commit("v1.0.0")
	// A in a guessed version region, B in the old placeholder, C untranslated in deDE.
	r.write("locale/enUS.lua", file(reg("next", b), reg("1.1.0", a), reg("1.0.0", old)))
	r.write("locale/deDE.lua", file(reg("1.1.0", `L["C"] = "c"`)))
	r.commit()
	p := strings.Join(checkToken(t, r), "\n")
	for _, want := range []string{`enUS.lua: new key "A" is in region "1.1.0"`, `enUS.lua: new key "B" is in region "next"`, `deDE.lua: new key "C"`} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q in:\n%s", want, p)
		}
	}
}

func TestCheckTokenIgnoresCommentedStubs(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("1.0.0", old)))
	r.commit("v1.0.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a), reg("1.0.0", old)))
	r.write("locale/deDE.lua", file(reg(TokenRegion, stubA), reg("1.0.0", stubB)))
	r.commit()
	if p := checkToken(t, r); len(p) != 0 {
		t.Errorf("problems: %v", p)
	}
}

func TestCheckTokenIgnoresPreReleaseTags(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("1.0.0", old)))
	r.commit("v1.0.0")
	r.write("locale/enUS.lua", file(reg("1.1.0", a), reg("1.0.0", old)))
	r.commit("v1.1.0-beta.1")
	if p := checkToken(t, r); len(p) != 1 {
		t.Errorf("want one problem, got %v", p)
	}
}

func TestCheckTokenNoTagsEveryKeyIsNew(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("1.0.0", old)))
	r.commit()
	if p := checkToken(t, r); len(p) != 1 {
		t.Errorf("want one problem, got %v", p)
	}
}

func TestCheckTokenIgnoresNamedDeletedFile(t *testing.T) {
	r := newTestRepo(t)
	r.write("Libs/Foo/locale/enUS.lua", file(reg("1.0.0", a, b, old)))
	r.commit("v1.0.0")
	r.git("rm", "-q", "-r", "Libs")
	r.write("Addon/locale/enUS.lua", file(reg(TokenRegion, a, c)))
	r.commit()
	dir := filepath.Join(r.root, "Addon/locale")

	_, err := CheckToken(dir)
	if err == nil || !strings.Contains(err.Error(), "--ignore-deleted Libs/Foo/locale/enUS.lua") {
		t.Fatalf("err = %v", err)
	}
	if p, err := CheckToken(dir, "Libs/Foo/locale/enUS.lua"); err != nil || len(p) != 0 {
		t.Errorf("ignored: problems %v, err %v", p, err)
	}
}

func TestCheckTokenFailsOnUnparsableTokenRegion(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, `L["A"] = "one " ..`, `"two"`)))
	r.commit()
	_, err := CheckToken(filepath.Join(r.root, "locale"))
	if err == nil || !strings.Contains(err.Error(), "cannot parse line") {
		t.Errorf("want a parse error, got %v", err)
	}
}
