package locale

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type testRepo struct {
	t    *testing.T
	root string
}

func newTestRepo(t *testing.T) testRepo {
	t.Helper()
	r := testRepo{t, t.TempDir()}
	r.git("init", "-q")
	return r
}

func (r testRepo) git(args ...string) {
	r.t.Helper()
	c := exec.Command("git", append([]string{"-C", r.root}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := c.CombinedOutput(); err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (r testRepo) write(path, content string) {
	r.t.Helper()
	full := filepath.Join(r.root, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r testRepo) read(path string) string {
	r.t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.root, path))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(raw)
}

func (r testRepo) commit(tags ...string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", "c")
	for _, tag := range tags {
		r.git("tag", tag)
	}
}

func (r testRepo) writeBack(dir string) {
	r.t.Helper()
	plan, err := PlanWriteBack(filepath.Join(r.root, dir))
	if err != nil {
		r.t.Fatal(err)
	}
	if err := Apply(plan); err != nil {
		r.t.Fatal(err)
	}
}

func (r testRepo) want(path, content string) {
	r.t.Helper()
	if got := r.read(path); got != content {
		r.t.Errorf("%s:\n%s\nwant:\n%s", path, got, content)
	}
}

// file builds a locale file from regions, each "name", "line", "line"...
func file(regions ...[]string) string {
	var b strings.Builder
	b.WriteString("local L = {}\n")
	for _, r := range regions {
		b.WriteString("\n--#region " + r[0] + "\n")
		for _, l := range r[1:] {
			b.WriteString(l + "\n")
		}
		b.WriteString("--#endregion\n")
	}
	return b.String()
}

func reg(name string, lines ...string) []string { return append([]string{name}, lines...) }

const (
	a     = `L["A"] = "a"`
	b     = `L["B"] = "b"`
	c     = `L["C"] = "c"`
	old   = `L["Old"] = "old"`
	stubA = `-- L["A"] = "a"`
	stubB = `-- L["B"] = "b"`
	deA   = `L["A"] = "ah"`
)

func TestWriteBackMovesOnlyReleasedKeys(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a), reg("1.0.0", old)))
	r.write("locale/deDE.lua", file(reg(TokenRegion, stubA), reg("1.0.0")))
	r.commit("v1.1.0")
	// B merged after the tag.
	r.write("locale/enUS.lua", file(reg(TokenRegion, a, b), reg("1.0.0", old)))
	r.write("locale/deDE.lua", file(reg(TokenRegion, deA, stubB), reg("1.0.0")))
	r.commit()

	r.writeBack("locale")
	want := file(reg(TokenRegion, b), reg("v1.1.0", a), reg("1.0.0", old))
	r.want("locale/enUS.lua", want)
	r.want("locale/deDE.lua", file(reg(TokenRegion, stubB), reg("v1.1.0", deA), reg("1.0.0")))

	// Running again, as a retry does, changes nothing.
	plan, err := PlanWriteBack(filepath.Join(r.root, "locale"))
	if err != nil || len(plan) != 0 {
		t.Errorf("second run: plan %v, err %v", plan, err)
	}
}

func TestWriteBackAfterFailedWriteBackUsesFirstRelease(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a, b)))
	r.commit("v1.2.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a, b, c)))
	// A pre-release does not release C.
	r.commit("v1.3.0-beta1")

	r.writeBack("locale")
	r.want("locale/enUS.lua", file(reg(TokenRegion, c), reg("v1.2.0", b), reg("v1.1.0", a)))
}

func TestWriteBackIgnoresTagsNotMerged(t *testing.T) {
	r := newTestRepo(t)
	r.commit()
	r.git("checkout", "-q", "-b", "side")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.write("side.txt", "side")
	r.commit("v9.0.0")
	r.git("checkout", "-q", "-")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit()

	r.writeBack("locale")
	r.want("locale/enUS.lua", file(reg(TokenRegion, a)))
}

func TestWriteBackReAddedKeyIsNew(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit("v1.0.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit()

	r.writeBack("locale")
	r.want("locale/enUS.lua", file(reg(TokenRegion, a)))
}

// A merge can leave a written-back key under the token as well.
func TestWriteBackMergesIntoExistingRegion(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion), reg("1.1.0", a, b)))
	r.write("locale/deDE.lua", file(reg(TokenRegion), reg("1.1.0", stubA)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a, c), reg("1.1.0", a, b)))
	r.write("locale/deDE.lua", file(reg(TokenRegion, deA, stubB), reg("1.1.0", stubA)))
	r.commit()

	r.writeBack("locale")
	r.want("locale/enUS.lua", file(reg(TokenRegion, c), reg("1.1.0", a, b)))
	r.want("locale/deDE.lua", file(reg(TokenRegion), reg("1.1.0", deA, stubB)))
}

func TestWriteBackRefusesConflictingText(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("v1.1.0", a)))
	r.commit("v1.1.0")
	content := file(reg(TokenRegion, deA), reg("v1.1.0", a))
	r.write("locale/enUS.lua", content)

	_, err := PlanWriteBack(filepath.Join(r.root, "locale"))
	if err == nil || !strings.Contains(err.Error(), "different text") {
		t.Fatalf("err = %v", err)
	}
}

func TestWriteBackRefusesConflictingTextBeyondFirstMatch(t *testing.T) {
	for name, regions := range map[string][][]string{
		"after a stub":   {reg(TokenRegion, deA), reg("v1.1.0", stubA, a)},
		"another region": {reg(TokenRegion, deA), reg("v1.1.0"), reg("1.0.0", a)},
	} {
		r := newTestRepo(t)
		r.write("locale/enUS.lua", file(reg("v1.1.0", a)))
		r.commit("v1.1.0")
		r.write("locale/enUS.lua", file(regions...))

		_, err := PlanWriteBack(filepath.Join(r.root, "locale"))
		if err == nil || !strings.Contains(err.Error(), "different text") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestWriteBackIgnoresBlockComments(t *testing.T) {
	block := []string{"--[[", deA, "]]"}
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a), reg("v1.1.0", block...))+strings.Join(block, "\n")+"\n")

	r.writeBack("locale")
	r.want("locale/enUS.lua", file(reg(TokenRegion), reg("v1.1.0", append(block, a)...))+strings.Join(block, "\n")+"\n")
}

func TestMaskBlockComments(t *testing.T) {
	for name, tc := range map[string]struct{ in, want []string }{
		"level":              {[]string{"--[=[", "]]", deA, "]=]", a}, []string{"", "", "", "", a}},
		"after code":         {[]string{"local x = 1 --[[", deA, "]]"}, []string{"local x = 1 ", "", ""}},
		"closed on one line": {[]string{a + "--[[ x ]]", deA}, []string{a, deA}},
		"inside a string":    {[]string{`L["X"] = "--[["`, a}, []string{`L["X"] = "--[["`, a}},
		"inside long string": {[]string{`L["X"] = [[`, "--[[", "]]", a}, []string{`L["X"] = [[`, "--[[", "]]", a}},
		"in a line comment":  {[]string{"-- see --[[", a}, []string{"-- see --[[", a}},
	} {
		if got := maskBlockComments(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestQuoteFor(t *testing.T) {
	for _, tc := range []struct{ goos, in, want string }{
		{"linux", "Libs/enUS.lua", "Libs/enUS.lua"},
		{"linux", "it's a dir", `'it'\''s a dir'`},
		{"linux", `a\b`, `'a\b'`},
		{"windows", ".", "."},
		{"windows", `C:\Addon\locale`, `C:\Addon\locale`},
		{"windows", "My Addon", `"My Addon"`},
		{"windows", `C:\My Addon\`, `"C:/My Addon/"`},
	} {
		if got := quoteFor(tc.goos, tc.in); got != tc.want {
			t.Errorf("%s %q: got %s, want %s", tc.goos, tc.in, got, tc.want)
		}
	}
}

func TestWriteBackKeepsCommentCloserBeforeStub(t *testing.T) {
	closing := []string{"--[[", "old", "]] " + stubA}
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("1.1.0", a)))
	r.write("locale/deDE.lua", file(reg("1.1.0", stubA)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a), reg("1.1.0", a)))
	r.write("locale/deDE.lua", file(reg(TokenRegion, deA), reg("1.1.0", closing...)))

	r.writeBack("locale")
	r.want("locale/deDE.lua", file(reg(TokenRegion), reg("1.1.0", append(closing, deA)...)))
}

func TestWriteBackKeepsCommentsWhenReplacingStub(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("1.1.0", a)))
	r.write("locale/deDE.lua", file(reg("1.1.0", stubA)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a), reg("1.1.0", a)))
	r.write("locale/deDE.lua", file(reg(TokenRegion, "-- note on A", deA), reg("1.1.0", stubA)))

	r.writeBack("locale")
	r.want("locale/deDE.lua", file(reg(TokenRegion), reg("1.1.0", "-- note on A", deA)))
}

func TestWriteBackRefusesConflictingTextInNewRegion(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a, deA)))

	_, err := PlanWriteBack(filepath.Join(r.root, "locale"))
	if err == nil || !strings.Contains(err.Error(), "different text") {
		t.Fatalf("err = %v", err)
	}
}

func TestWriteBackRefusesUnterminatedLastRegion(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a))+"\n--#region misc\n")
	r.commit("v1.0.0")

	_, err := PlanWriteBack(filepath.Join(r.root, "locale"))
	if err == nil || !strings.Contains(err.Error(), "--#endregion") {
		t.Fatalf("err = %v", err)
	}
}

func TestWriteBackRefusesUndetectedMove(t *testing.T) {
	r := newTestRepo(t)
	r.write("Old/locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit("v1.0.0")
	r.git("rm", "-q", "-r", "Old")
	// Too different from the old file for git to call it a rename.
	rewritten := []string{a}
	for i := range 20 {
		rewritten = append(rewritten, fmt.Sprintf(`L["New%d"] = "new"`, i))
	}
	r.write("New/locale/enUS.lua", file(reg(TokenRegion, rewritten...)))
	r.commit()

	_, err := PlanWriteBack(filepath.Join(r.root, "New/locale"))
	if err == nil || !strings.Contains(err.Error(), "was deleted since") {
		t.Fatalf("err = %v", err)
	}
}

func TestWriteBackKeepsCommentsOfRepeatedKey(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a, "-- Options section", a)))

	r.writeBack("locale")
	r.want("locale/enUS.lua", file(reg(TokenRegion), reg("v1.1.0", "-- Options section", a)))
}

func TestWriteBackIgnoresUnrelatedDeletedFile(t *testing.T) {
	r := newTestRepo(t)
	r.write("Libs/Foo/locale/enUS.lua", file(reg("1.0.0", old)))
	r.commit("v1.0.0")
	r.git("rm", "-q", "-r", "Libs")
	r.write("Addon/locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit()

	r.writeBack("Addon/locale")
	r.want("Addon/locale/enUS.lua", file(reg(TokenRegion, a)))
}

func TestWriteBackIgnoresNamedDeletedFile(t *testing.T) {
	r := newTestRepo(t)
	r.write("Libs/Foo/locale/enUS.lua", file(reg("1.0.0", a, b, old)))
	r.commit("v1.0.0")
	r.git("rm", "-q", "-r", "Libs")
	r.write("Addon/locale/enUS.lua", file(reg(TokenRegion, a, c)))
	r.commit()
	dir := filepath.Join(r.root, "Addon/locale")

	_, err := PlanWriteBack(dir)
	if err == nil || !strings.Contains(err.Error(), "--ignore-deleted Libs/Foo/locale/enUS.lua") {
		t.Fatalf("err = %v", err)
	}
	plan, err := PlanWriteBack(dir, "Libs/Foo/locale/enUS.lua")
	if err != nil || len(plan) != 0 {
		t.Errorf("ignored: plan %v, err %v", plan, err)
	}
}

func TestWriteBackFollowsRenamesPerAddon(t *testing.T) {
	r := newTestRepo(t)
	r.write("Old/locale/enUS.lua", file(reg(TokenRegion, a)))
	r.write("Other/locale/enUS.lua", file(reg(TokenRegion, b)))
	r.commit("v1.0.0")
	r.git("mv", "Old", "New")
	// Added to New after the tag; Other having it does not release it here.
	r.write("New/locale/enUS.lua", file(reg(TokenRegion, a, b)))
	r.commit()

	r.writeBack("New/locale")
	r.want("New/locale/enUS.lua", file(reg(TokenRegion, b), reg("v1.0.0", a)))
}

func TestWriteBackKeepsCRLFAndComments(t *testing.T) {
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	r := newTestRepo(t)
	r.write("locale/enUS.lua", crlf(file(reg(TokenRegion, "-- note on A", a))))
	r.commit("v1.0.0")

	r.writeBack("locale")
	r.want("locale/enUS.lua", crlf(file(reg(TokenRegion), reg("v1.0.0", "-- note on A", a))))
}

func TestWriteBackRefusesUnparsableRegion(t *testing.T) {
	for name, content := range map[string]string{
		"multi-line value": file(reg(TokenRegion, `L["A"] = [[`, `a]]`)),
		"unterminated":     "--#region " + TokenRegion + "\n" + a + "\n",
	} {
		r := newTestRepo(t)
		r.write("locale/enUS.lua", content)
		r.commit("v1.0.0")
		if _, err := PlanWriteBack(filepath.Join(r.root, "locale")); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestWriteBackRefusesShallowClone(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))
	r.commit()
	r.commit()
	clone := filepath.Join(t.TempDir(), "clone")
	r.git("clone", "-q", "--depth", "1", "file://"+r.root, clone)

	_, err := PlanWriteBack(filepath.Join(clone, "locale"))
	if err == nil || !strings.Contains(err.Error(), "shallow") {
		t.Fatalf("err = %v", err)
	}
}

func TestWriteBackRefusesToDropBlockNote(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("v1.1.0", a)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a+" --[[ note ]]"), reg("v1.1.0", a)))

	_, err := PlanWriteBack(filepath.Join(r.root, "locale"))
	if err == nil || !strings.Contains(err.Error(), "different text") {
		t.Fatalf("err = %v", err)
	}
}

func TestWriteBackMergesMatchingBlockNoteOnce(t *testing.T) {
	noted := a + " --[[ note ]]"
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("v1.1.0", a)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, noted), reg("v1.1.0", noted)))

	r.writeBack("locale")
	r.want("locale/enUS.lua", file(reg(TokenRegion), reg("v1.1.0", noted)))
}

func TestWriteBackAddsRepeatedKeyOnceAfterSharedStub(t *testing.T) {
	closing := []string{"--[[", "old", "]] " + stubA}
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg("1.1.0", a)))
	r.write("locale/deDE.lua", file(reg("1.1.0", stubA)))
	r.commit("v1.1.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a), reg("1.1.0", a)))
	r.write("locale/deDE.lua", file(reg(TokenRegion, deA, deA), reg("1.1.0", closing...)))

	r.writeBack("locale")
	r.want("locale/deDE.lua", file(reg(TokenRegion), reg("1.1.0", append(closing, deA)...)))
}

func TestWriteBackKeyInBlockCommentIsNotReleased(t *testing.T) {
	r := newTestRepo(t)
	r.write("locale/enUS.lua", file(reg(TokenRegion, "--[[", a, "]]")))
	r.commit("v1.0.0")
	r.write("locale/enUS.lua", file(reg(TokenRegion, a)))

	r.writeBack("locale")
	r.want("locale/enUS.lua", file(reg(TokenRegion, a)))
}
