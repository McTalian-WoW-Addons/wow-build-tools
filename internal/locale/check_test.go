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
