package locale

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func lua(parts ...string) string { return strings.Join(parts, "\n") + "\n" }

const (
	tokenOpen = "--#region @project-version@"
	end       = "--#endregion"
)

var (
	base = lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end)
	// main after the write-back of A: moved under v1.3.0, B stays.
	moved = lua(tokenOpen, `L["B"] = "b"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end)
)

func TestMergeAdditions(t *testing.T) {
	tests := []struct {
		name               string
		base, ours, theirs string
		want               string
		wantErr            string
	}{
		{
			name:   "token block edited by both: write-back moved A, PR added C",
			base:   base,
			ours:   lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs: moved,
			want:   lua(tokenOpen, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
		},
		{
			name:   "rebase orientation gives the same result",
			base:   base,
			ours:   moved,
			theirs: lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			want:   lua(tokenOpen, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
		},
		{
			name:   "PR key added above a key that moved",
			base:   base,
			ours:   lua(tokenOpen, `L["C"] = "c"`, `L["A"] = "a"`, `L["B"] = "b"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs: moved,
			want:   lua(tokenOpen, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
		},
		{
			name:   "key merged after the tag stays under the token next to the PR key",
			base:   base,
			ours:   lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `-- shown on login`, `L["C"] = "c"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs: lua(tokenOpen, `L["B"] = "b"`, `L["D"] = "d"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			want:   lua(tokenOpen, `L["B"] = "b"`, `L["D"] = "d"`, `-- shown on login`, `L["C"] = "c"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
		},
		{
			name:   "two PRs add keys: keep both",
			base:   base,
			ours:   lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs: lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["D"] = "d"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			want:   lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["D"] = "d"`, `L["C"] = "c"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
		},
		{
			name:   "translation file: commented stub added",
			base:   lua(tokenOpen, `-- L["A"] = ""`, end),
			ours:   lua(tokenOpen, `-- L["A"] = ""`, `L["C"] = "ç"`, `-- L["E"] = ""`, end),
			theirs: lua(tokenOpen, end, "", "--#region v1.3.0", `-- L["A"] = ""`, end),
			want:   lua(tokenOpen, `L["C"] = "ç"`, `-- L["E"] = ""`, end, "", "--#region v1.3.0", `-- L["A"] = ""`, end),
		},
		{
			name:   "same key, same text on both sides: once",
			base:   base,
			ours:   lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs: lua(tokenOpen, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			want:   lua(tokenOpen, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
		},
		{
			name:    "same key, different text",
			base:    base,
			ours:    lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["C"] = "one"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs:  lua(tokenOpen, `L["B"] = "b"`, `L["C"] = "two"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			wantErr: `"C"`,
		},
		{
			name:    "PR changes an existing value",
			base:    base,
			ours:    lua(tokenOpen, `L["A"] = "changed"`, `L["B"] = "b"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs:  moved,
			wantErr: "changes or removes existing lines",
		},
		{
			name:    "PR removes a key",
			base:    base,
			ours:    lua(tokenOpen, `L["B"] = "b"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs:  moved,
			wantErr: "changes or removes existing lines",
		},
		{
			name:    "PR adds a key under a version region",
			base:    base,
			ours:    lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, `L["C"] = "c"`, end),
			theirs:  moved,
			wantErr: "not the token region",
		},
		{
			name:    "PR adds a line that is not a key",
			base:    base,
			ours:    lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `local x = 1`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs:  moved,
			wantErr: "not a locale key",
		},
		{
			name:    "PR adds a key base already has",
			base:    base,
			ours:    lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["Old"] = "old"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs:  moved,
			wantErr: "already has",
		},
		{
			name:    "PR adds a dangling comment",
			base:    base,
			ours:    lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `-- note`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs:  moved,
			wantErr: "comment with no key",
		},
		{
			name:    "PR adds a new region",
			base:    base,
			ours:    base + lua("", "--#region v9.9.9", `L["Z"] = "z"`, end),
			theirs:  moved,
			wantErr: "not a locale key",
		},
		{
			name:    "both sides change existing lines",
			base:    base,
			ours:    strings.Replace(base, `"old"`, `"ours"`, 1),
			theirs:  strings.Replace(base, `"old"`, `"theirs"`, 1),
			wantErr: "neither side",
		},
		{
			name:    "the other side has no token region",
			base:    base,
			ours:    lua(tokenOpen, `L["A"] = "a"`, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			theirs:  lua("--#region v1.3.0", `L["A"] = "a"`, `L["B"] = "b"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			wantErr: "no \"@project-version@\" region",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MergeAdditions(tt.base, tt.ours, tt.theirs)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// conflict runs a merge that is expected to stop on a conflict.
func (r testRepo) conflict(args ...string) {
	r.t.Helper()
	c := exec.Command("git", append([]string{"-C", r.root}, args...)...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := c.CombinedOutput(); err == nil {
		r.t.Fatalf("git %v did not conflict:\n%s", args, out)
	}
}

func TestResolveConflicts(t *testing.T) {
	prSide := lua(tokenOpen, `L["A"] = "a"`, `L["C"] = "c"`, `L["B"] = "b"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end)
	tests := []struct {
		name    string
		pr      string
		wantErr string
		want    string
	}{
		{
			name: "additive PR",
			pr:   prSide,
			want: lua(tokenOpen, `L["B"] = "b"`, `L["C"] = "c"`, end, "", "--#region v1.3.0", `L["A"] = "a"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
		},
		{
			name:    "PR edits a value next to the moved key",
			pr:      lua(tokenOpen, `L["A"] = "changed"`, `L["B"] = "b"`, end, "", "--#region v1.2.0", `L["Old"] = "old"`, end),
			wantErr: "changes or removes existing lines",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTestRepo(t)
			r.git("checkout", "-q", "-b", "main")
			r.write("Addon/locale/enUS.lua", base)
			r.commit()
			r.git("checkout", "-q", "-b", "pr")
			r.write("Addon/locale/enUS.lua", tt.pr)
			r.commit()
			r.git("checkout", "-q", "main")
			r.write("Addon/locale/enUS.lua", moved)
			r.commit()
			r.git("checkout", "-q", "pr")
			r.conflict("merge", "main")
			conflicted := r.read("Addon/locale/enUS.lua")

			files, err := ResolveConflicts(r.root + "/Addon/locale")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				if got := r.read("Addon/locale/enUS.lua"); got != conflicted {
					t.Error("a refused resolve changed the file")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := WriteMerged(files); err != nil {
				t.Fatal(err)
			}
			if got := r.read("Addon/locale/enUS.lua"); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestResolveConflictsNone(t *testing.T) {
	r := newTestRepo(t)
	r.write("Addon/locale/enUS.lua", base)
	r.commit()
	files, err := ResolveConflicts(r.root + "/Addon/locale")
	if err != nil || len(files) != 0 {
		t.Fatalf("got %v, %v; want nothing", files, err)
	}
}
