package locale

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// MergeAdditions merges a locale file whose two sides conflict in git, such as
// an open PR against a write-back commit that moved keys out of the token
// region.
//
// It resolves only one shape: one side differs from base solely by adding
// entries (keys, or commented stubs, with the comment lines directly above
// them) under the token region. The other side is kept as it is, and those
// entries are added under its token region. Anything else is an error and
// nothing is merged: a changed or removed line, an added line that is not a
// locale entry, a key base already has, an entry outside the token region, a
// key the other side translates with different text, or a token region the
// other side lacks. Either side may be the additive one, so merge and rebase
// behave the same.
func MergeAdditions(base, ours, theirs string) (string, error) {
	adds, errOurs := additions(base, ours)
	if errOurs == nil {
		return mergeSide(theirs, adds)
	}
	adds, errTheirs := additions(base, theirs)
	if errTheirs == nil {
		return mergeSide(ours, adds)
	}
	return "", fmt.Errorf("neither side only adds keys under the token region\n    ours: %v\n    theirs: %v", errOurs, errTheirs)
}

// additions returns the entries side adds to base, or an error if side
// differs from base in any other way.
func additions(base, side string) ([]entry, error) {
	b, p := strings.Split(base, "\n"), strings.Split(side, "\n")
	extra, err := extraLines(b, p)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, l := range b {
		if m := entryRe.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			known[m[2]] = true
		}
	}
	return addedEntries(p, extra, known)
}

// extraLines returns the indexes of the lines of p that are not base lines,
// which must all be in p, in order.
func extraLines(b, p []string) ([]int, error) {
	var extra []int
	i := 0
	for n, l := range p {
		if i < len(b) && l == b[i] {
			i++
		} else {
			extra = append(extra, n)
		}
	}
	if i < len(b) {
		return nil, fmt.Errorf("it changes or removes existing lines, such as %q", strings.TrimSpace(b[i]))
	}
	return extra, nil
}

// isPlainComment reports whether t is a line comment that is neither a block
// comment nor a region marker.
func isPlainComment(t string) bool {
	return strings.HasPrefix(t, "--") && !strings.HasPrefix(t, "--[") && !strings.HasPrefix(t, "--#")
}

// addedEntries groups the added lines of p into entries.
func addedEntries(p []string, extra []int, known map[string]bool) ([]entry, error) {
	regions := findRegions(p)
	seen := map[string]bool{}
	var out []entry
	var pending []string
	last := -2
	for _, n := range extra {
		if n != last+1 && len(pending) > 0 {
			return nil, fmt.Errorf("it adds a comment with no key below it: %q", strings.TrimSpace(pending[0]))
		}
		last = n
		t := strings.TrimSpace(p[n])
		m := entryRe.FindStringSubmatch(t)
		switch {
		case m != nil:
			if err := checkAdded(regions, n, m[2], known, seen); err != nil {
				return nil, err
			}
			out = append(out, entry{key: m[2], commented: m[1] != "", lines: append(pending, p[n])})
			pending = nil
		case isPlainComment(t):
			pending = append(pending, p[n])
		default:
			return nil, fmt.Errorf("it adds a line that is not a locale key: %q", t)
		}
	}
	if len(pending) > 0 {
		return nil, fmt.Errorf("it adds a comment with no key below it: %q", strings.TrimSpace(pending[0]))
	}
	return out, nil
}

// checkAdded fails unless the key added at line n is new, added once, and
// under the token region.
func checkAdded(regions []region, n int, key string, known, seen map[string]bool) error {
	if known[key] || seen[key] {
		return fmt.Errorf("it adds key %q, which the file already has", key)
	}
	seen[key] = true
	for _, r := range regions {
		if r.start < n && r.end > n {
			if r.name != TokenRegion {
				return fmt.Errorf("it adds key %q under region %q, not the token region", key, r.name)
			}
			return nil
		}
	}
	return fmt.Errorf("it adds key %q outside the token region", key)
}

// hasKey reports whether code has an entry for key. A stub counts unless
// translatedOnly.
func hasKey(code []string, key string, translatedOnly bool) bool {
	for _, l := range code {
		m := entryRe.FindStringSubmatch(strings.TrimSpace(l))
		if m != nil && m[2] == key && (m[1] == "" || !translatedOnly) {
			return true
		}
	}
	return false
}

// mergeSide adds entries to the token region of other.
func mergeSide(other string, adds []entry) (string, error) {
	lines := strings.Split(other, "\n")
	for _, e := range adds {
		regions := findRegions(lines)
		var token *region
		for i, r := range regions {
			if r.name == TokenRegion && r.end >= 0 {
				token = &regions[i]
				break
			}
		}
		if token == nil {
			return "", fmt.Errorf("the other side has no %q region to add key %q to", TokenRegion, e.key)
		}
		code := maskBlockComments(lines)
		if !e.commented && conflicts(lines, code, e) {
			return "", fmt.Errorf("key %q is also translated with different text on the other side", e.key)
		}
		// Already there, as the same translation or, for a stub, in any form.
		if hasKey(code, e.key, !e.commented) {
			continue
		}
		var err error
		if lines, err = mergeEntry(lines, *token, e); err != nil {
			return "", err
		}
	}
	return strings.Join(lines, "\n"), nil
}

// Merged is a conflicted locale file resolved by ResolveConflicts.
type Merged struct {
	File    string
	content string
}

// ResolveConflicts resolves the files directly in dir that git lists as
// conflicted, using MergeAdditions on the three versions in the index. It
// writes nothing, and returns an error naming each file it could not resolve,
// unless every conflicted .lua file in dir is resolved. See WriteMerged.
// Conflicted files that are not .lua files in dir are not its business.
func ResolveConflicts(dir string) ([]Merged, error) {
	stages, err := conflictedStages(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(stages))
	for n := range stages {
		names = append(names, n)
	}
	sort.Strings(names)

	var merged []Merged
	var failed []string
	for _, n := range names {
		content, err := mergeConflicted(dir, n, stages[n])
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %v", n, err))
			continue
		}
		merged = append(merged, Merged{File: filepath.Join(dir, n), content: content})
	}
	if len(failed) > 0 {
		return nil, fmt.Errorf("cannot resolve, nothing was changed:\n  %s", strings.Join(failed, "\n  "))
	}
	return merged, nil
}

// conflictedStages maps each conflicted .lua file directly in dir to the index
// stages it has.
func conflictedStages(dir string) (map[string]map[string]bool, error) {
	out, err := git(dir, "ls-files", "-u", "-z")
	if err != nil {
		return nil, err
	}
	stages := map[string]map[string]bool{}
	for _, rec := range strings.Split(out, "\x00") {
		meta, name, ok := strings.Cut(rec, "\t")
		if !ok || strings.Contains(name, "/") || filepath.Ext(name) != ".lua" {
			continue
		}
		f := strings.Fields(meta)
		if stages[name] == nil {
			stages[name] = map[string]bool{}
		}
		stages[name][f[len(f)-1]] = true
	}
	return stages, nil
}

// mergeConflicted merges one conflicted file from its index stages.
func mergeConflicted(dir, name string, have map[string]bool) (string, error) {
	if !have["1"] || !have["2"] || !have["3"] {
		return "", fmt.Errorf("the conflict is not a content conflict (added or deleted on one side)")
	}
	var v [3]string
	for i := range v {
		s, err := git(dir, "show", fmt.Sprintf(":%d:./%s", i+1, name))
		if err != nil {
			return "", err
		}
		v[i] = s
	}
	return MergeAdditions(v[0], v[1], v[2])
}

// WriteMerged writes the files from ResolveConflicts. It does not stage them.
func WriteMerged(files []Merged) error {
	for _, m := range files {
		info, err := os.Stat(m.File)
		if err != nil {
			return err
		}
		if err := os.WriteFile(m.File, []byte(m.content), info.Mode()); err != nil {
			return err
		}
	}
	return nil
}
