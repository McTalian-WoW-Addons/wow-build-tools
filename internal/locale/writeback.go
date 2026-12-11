package locale

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/McTalian/wow-build-tools/internal/release"
)

// TokenRegion is the region name for keys whose release version is filled in
// by packaging, through the project-version token.
const TokenRegion = "@project-version@"

// referenceFile decides which keys a release shipped.
const referenceFile = "enUS.lua"

// entryRe matches a locale entry, or the commented-out stub of an untranslated
// one.
var entryRe = regexp.MustCompile(`^(--\s*)?L\["(.+?)"\]\s*=`)

// entry is one key in a region, with the comment lines written above it.
type entry struct {
	key       string
	commented bool
	lines     []string // comments, then the entry line itself
}

func (e entry) line() string { return strings.TrimSpace(e.lines[len(e.lines)-1]) }

// parseEntries splits a region body into entries. Trailing holds comment lines
// that no entry follows. A line that is neither is an error, because moving
// the entries around it could break the file.
func parseEntries(body []string) (entries []entry, trailing []string, err error) {
	for _, l := range body {
		t := strings.TrimSpace(l)
		switch m := entryRe.FindStringSubmatch(t); {
		case t == "":
		case m != nil:
			entries = append(entries, entry{key: m[2], commented: m[1] != "", lines: append(trailing, l)})
			trailing = nil
		case strings.HasPrefix(t, "--") && !strings.HasPrefix(t, "--[["):
			trailing = append(trailing, l)
		default:
			return nil, nil, fmt.Errorf("cannot parse line in a locale region: %q", t)
		}
	}
	return entries, trailing, nil
}

// keyRegions maps each translated (uncommented) key in content to the name of
// the region holding it, or "" outside any region.
func keyRegions(content string) map[string]string {
	keys := map[string]string{}
	current := ""
	for _, l := range maskBlockComments(strings.Split(content, "\n")) {
		t := strings.TrimSpace(l)
		if m := regionStartRe.FindStringSubmatch(t); m != nil {
			current = m[1]
		} else if regionEndRe.MatchString(t) {
			current = ""
		} else if m := entryRe.FindStringSubmatch(t); m != nil && m[1] == "" {
			keys[m[2]] = current
		}
	}
	return keys
}

// tokenKeys lists the keys under the token region in content, stubs included.
func tokenKeys(content string) ([]string, error) {
	lines := strings.Split(content, "\n")
	var keys []string
	for _, r := range findRegions(lines) {
		if r.name != TokenRegion {
			continue
		}
		if r.end < 0 {
			return nil, fmt.Errorf("region %q has no matching --#endregion", TokenRegion)
		}
		entries, _, err := parseEntries(lines[r.start+1 : r.end])
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			keys = append(keys, e.key)
		}
	}
	return keys, nil
}

// contentFunc reads the reference file at a tag. open holds the keys still
// being looked for.
type contentFunc func(tag string, open map[string]bool) (string, bool, error)

// releasedVersions returns, for each pending key that a release already
// shipped, the version region it belongs in. tags are newest first and
// contentAt returns the reference file at a tag, given the keys still being
// looked for.
//
// A key is released if the newest tag has it. Walking back through the tags
// that shipped it under the token finds the first one; a tag that has it under
// a version region ends the walk with that region. A tag without the key also
// ends it, so a key that was removed and added again counts as new.
func releasedVersions(pending []string, tags []string, contentAt contentFunc) (map[string]string, error) {
	open := map[string]bool{}
	for _, k := range pending {
		open[k] = true
	}
	versions := map[string]string{}
	for _, tag := range tags {
		if len(open) == 0 {
			break
		}
		content, found, err := contentAt(tag, open)
		if err != nil {
			return nil, err
		}
		if !found {
			break
		}
		step(open, versions, keyRegions(content), tag)
	}
	return versions, nil
}

// step applies one tag, with keys mapped to their regions there, to the walk.
func step(open map[string]bool, versions, keys map[string]string, tag string) {
	for k := range open {
		name, ok := keys[k]
		switch {
		case !ok:
			delete(open, k)
		case name == TokenRegion:
			versions[k] = tag
		default:
			if _, err := release.ParseVersion(name); err != nil {
				name = tag
			}
			versions[k] = name
			delete(open, k)
		}
	}
}

// sameVersion reports whether two region names are the same version, so that
// "1.2.3" and "v1.2.3" share a region.
func sameVersion(a, b string) bool {
	va, errA := release.ParseVersion(a)
	vb, errB := release.ParseVersion(b)
	return errA == nil && errB == nil && va == vb
}

// takeReleased removes released entries from every token region and returns
// them grouped by version.
func takeReleased(lines []string, versions map[string]string) ([]string, map[string][]entry, error) {
	moved := map[string][]entry{}
	regions := findRegions(lines)
	// Bottom up, so earlier line indexes stay valid.
	for i := len(regions) - 1; i >= 0; i-- {
		r := regions[i]
		if r.name != TokenRegion {
			continue
		}
		entries, trailing, err := parseEntries(lines[r.start+1 : r.end])
		if err != nil {
			return nil, nil, err
		}
		var kept []string
		taken := map[string][]entry{}
		for _, e := range entries {
			if v, ok := versions[e.key]; ok {
				taken[v] = append(taken[v], e)
			} else {
				kept = append(kept, e.lines...)
			}
		}
		if len(taken) == 0 {
			continue
		}
		for v, es := range taken {
			moved[v] = append(es, moved[v]...)
		}
		lines = slices.Concat(lines[:r.start+1], kept, trailing, lines[r.end:])
	}
	return lines, moved, nil
}

// newComments returns the comment lines of e that the region r does not have.
func newComments(lines []string, r region, e entry) []string {
	var comments []string
	for _, c := range e.lines[:len(e.lines)-1] {
		if !slices.ContainsFunc(lines[r.start+1:r.end], func(l string) bool {
			return strings.TrimSpace(l) == strings.TrimSpace(c)
		}) {
			comments = append(comments, c)
		}
	}
	return comments
}

// luaTokenRe matches a quoted string, the opener of a long comment or long
// string, or the start of a line comment.
var luaTokenRe = regexp.MustCompile(`"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|(--)?\[(=*)\[|--`)

// longBracket is a long comment or long string that is still open.
type longBracket struct {
	closer  string // empty if none is open
	comment bool
}

// maskLine returns l without any block comment text, and what is still open at
// the end of it.
func maskLine(l string, open longBracket) (string, longBracket) {
	var code strings.Builder
	for l != "" {
		if open.closer != "" {
			_, rest, found := strings.Cut(l, open.closer)
			if !open.comment {
				code.WriteString(l[:len(l)-len(rest)])
			}
			if !found {
				return code.String(), open
			}
			l, open = rest, longBracket{}
			continue
		}
		m := luaTokenRe.FindStringSubmatchIndex(l)
		if m == nil || l[m[0]:m[1]] == "--" {
			break
		}
		end := m[1]
		if m[4] >= 0 {
			open = longBracket{"]" + l[m[4]:m[5]] + "]", m[2] >= 0}
			if open.comment {
				end = m[0]
			}
		}
		code.WriteString(l[:end])
		l = l[m[1]:]
	}
	code.WriteString(l)
	return code.String(), open
}

// maskBlockComments returns lines without block comment text, keeping line
// indexes the same.
func maskBlockComments(lines []string) []string {
	code := make([]string, len(lines))
	var open longBracket
	for i, l := range lines {
		code[i], open = maskLine(l, open)
	}
	return code
}

// conflicts reports whether any of lines translates the key of e differently.
// code is lines without block comment text. A block comment on the entry line of
// e counts as different unless the other line has it too, so it is never
// dropped.
func conflicts(lines, code []string, e entry) bool {
	want, _ := maskLine(e.line(), longBracket{})
	annotated := want != e.line()
	want = strings.TrimSpace(want)
	for i, l := range code {
		t := strings.TrimSpace(l)
		m := entryRe.FindStringSubmatch(t)
		if m == nil || m[1] != "" || m[2] != e.key {
			continue
		}
		if t != want || annotated && strings.TrimSpace(lines[i]) != e.line() {
			return true
		}
	}
	return false
}

// findKey returns the index of the line in the region r that holds key, or -1,
// and whether that line is a stub. A translation is preferred over a stub.
func findKey(code []string, r region, key string) (at int, stub bool) {
	at = -1
	for i := r.start + 1; i < r.end; i++ {
		m := entryRe.FindStringSubmatch(strings.TrimSpace(code[i]))
		if m == nil || m[2] != key {
			continue
		}
		if m[1] == "" {
			return i, false
		}
		if at < 0 {
			at, stub = i, true
		}
	}
	return at, stub
}

// mergeEntry adds e to the region r. A key the region already has is kept
// once, and a translation wins over a stub. A different translation anywhere in
// the file is an error. Comments are kept either way.
func mergeEntry(lines []string, r region, e entry) ([]string, error) {
	code := maskBlockComments(lines)
	if !e.commented && conflicts(lines, code, e) {
		return nil, fmt.Errorf("key %q, bound for %q, is also translated with different text", e.key, r.name)
	}
	i, stub := findKey(code, r, e.key)
	switch {
	case i < 0:
		return slices.Insert(lines, r.end, e.lines...), nil
	case e.commented || !stub:
		return slices.Insert(lines, i, newComments(lines, r, e)...), nil
	}
	added := append(newComments(lines, r, e), e.lines[len(e.lines)-1])
	// A stub after a closing "]]" shares its line, which must stay.
	if code[i] != lines[i] {
		return slices.Insert(lines, i+1, added...), nil
	}
	return slices.Replace(lines, i, i+1, added...), nil
}

// findVersion returns the index of the closed region for version, or -1.
func findVersion(regions []region, version string) int {
	return slices.IndexFunc(regions, func(r region) bool {
		return r.end >= 0 && sameVersion(r.name, version)
	})
}

// mergeInto adds entries to the region for version, which must exist.
func mergeInto(lines []string, version string, entries []entry) ([]string, error) {
	for _, e := range entries {
		regions := findRegions(lines)
		var err error
		if lines, err = mergeEntry(lines, regions[findVersion(regions, version)], e); err != nil {
			return nil, err
		}
	}
	return lines, nil
}

// insertRegion adds an empty region for version above the first older one, or
// after the last region.
func insertRegion(lines []string, version, eol string) ([]string, error) {
	block := []string{"--#region " + version + eol, "--#endregion" + eol}

	v, _ := release.ParseVersion(version)
	regions := findRegions(lines)
	for _, r := range regions {
		if o, err := release.ParseVersion(r.name); err == nil && o.Less(v) {
			return slices.Insert(lines, r.start, append(block, eol)...), nil
		}
	}
	last := regions[len(regions)-1]
	if last.end < 0 {
		return nil, fmt.Errorf("region %q has no matching --#endregion", last.name)
	}
	return slices.Insert(lines, last.end+1, append([]string{eol}, block...)...), nil
}

// moveReleased moves released keys in one file from the token region to their
// version regions. It returns the new content and how many keys moved.
func moveReleased(content string, versions map[string]string) (string, int, error) {
	eol := ""
	if strings.Contains(content, "\r\n") {
		eol = "\r"
	}
	lines, moved, err := takeReleased(strings.Split(content, "\n"), versions)
	if err != nil {
		return "", 0, err
	}
	names := make([]string, 0, len(moved))
	for v := range moved {
		names = append(names, v)
	}
	sort.Strings(names)
	count := 0
	for _, v := range names {
		count += len(moved[v])
		if findVersion(findRegions(lines), v) < 0 {
			if lines, err = insertRegion(lines, v, eol); err != nil {
				return "", 0, err
			}
		}
		if lines, err = mergeInto(lines, v, moved[v]); err != nil {
			return "", 0, err
		}
	}
	return strings.Join(lines, "\n"), count, nil
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s in %s: %w", args[0], dir, err)
	}
	return string(out), nil
}

// releaseTags lists the MAJOR.MINOR.PATCH tags reachable from HEAD, newest
// first. Pre-release tags are not releases here.
func releaseTags(dir string) ([]string, error) {
	shallow, err := git(dir, "rev-parse", "--is-shallow-repository")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(shallow) == "true" {
		return nil, fmt.Errorf("%s is a shallow clone, so released keys cannot be found; fetch the full history and tags", dir)
	}
	out, err := git(dir, "tag", "--list", "--merged", "HEAD")
	if err != nil {
		return nil, err
	}
	var tags []string
	for _, t := range strings.Fields(out) {
		if _, err := release.ParseVersion(t); err == nil {
			tags = append(tags, t)
		}
	}
	sort.SliceStable(tags, func(i, j int) bool {
		a, _ := release.ParseVersion(tags[i])
		b, _ := release.ParseVersion(tags[j])
		return b.Less(a)
	})
	return tags, nil
}

// referenceAt returns a func that reads the reference file of localeDir as it
// was at a tag, following a rename such as a moved addon folder. Found is false
// if the tag has no such file. It is an error if the file may have moved without
// git detecting the rename; ignored lists deleted paths known to be other files.
func referenceAt(localeDir string, ignored []string) (contentFunc, error) {
	prefix, err := git(localeDir, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	current := strings.TrimSpace(prefix) + referenceFile
	return func(tag string, open map[string]bool) (string, bool, error) {
		if out, err := git(localeDir, "show", tag+":"+current); err == nil {
			return out, true, nil
		}
		renames, err := git(localeDir, "diff", "--name-status", "-z", "--find-renames", "--diff-filter=R", tag, "HEAD")
		if err != nil {
			return "", false, err
		}
		// Records are: status, old path, new path.
		fields := strings.Split(renames, "\x00")
		for i := 0; i+2 < len(fields); i += 3 {
			if fields[i+2] == current {
				out, err := git(localeDir, "show", tag+":"+fields[i+1])
				return out, err == nil, err
			}
		}
		return "", false, checkNoLostReference(localeDir, tag, open, ignored)
	}, nil
}

// checkNoLostReference fails if a reference file holding any of the open keys
// was deleted since tag: it may be this one, moved and edited too much for git
// to call it a rename. Counting its keys as unreleased would be silently wrong.
// Paths in ignored are skipped.
func checkNoLostReference(dir, tag string, open map[string]bool, ignored []string) error {
	deleted, err := git(dir, "diff", "--name-only", "-z", "--find-renames", "--diff-filter=D", tag, "HEAD")
	if err != nil {
		return err
	}
	for _, p := range strings.Split(deleted, "\x00") {
		if path.Base(p) != referenceFile || slices.Contains(ignored, p) {
			continue
		}
		// Deleted paths are relative to the repository root, as tag:path is.
		content, err := git(dir, "show", tag+":"+p)
		if err != nil {
			return err
		}
		if hasAny(keyRegions(content), open) {
			return fmt.Errorf("%s has no matching file at %s, but %s was deleted since, so released keys cannot be found; move them to their version regions by hand, or pass --ignore-deleted %s if it is another file", referenceFile, tag, p, ShellQuote(p))
		}
	}
	return nil
}

// ShellQuote quotes s, if needed, so that a suggested command can be pasted
// into a shell.
func ShellQuote(s string) string { return quoteFor(runtime.GOOS, s) }

var (
	plainArgRe        = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
	plainWindowsArgRe = regexp.MustCompile(`^[A-Za-z0-9_./\\:-]+$`)
)

// quoteFor is ShellQuote for an operating system. cmd.exe does not treat single
// quotes as quotes, so Windows gets double quotes. Backslashes become slashes
// there, because a trailing one would escape the closing quote.
func quoteFor(goos, s string) string {
	if goos == "windows" {
		if plainWindowsArgRe.MatchString(s) {
			return s
		}
		return `"` + strings.ReplaceAll(s, `\`, "/") + `"`
	}
	if plainArgRe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func hasAny(keys map[string]string, open map[string]bool) bool {
	for k := range open {
		if _, ok := keys[k]; ok {
			return true
		}
	}
	return false
}

// Moved describes the keys moved, or to be moved, in one file.
type Moved struct {
	File    string
	Keys    int
	content string
}

type localeFile struct{ path, content string }

// readLocaleFiles reads every .lua file in localeDir and the keys any of them
// has under the token region.
func readLocaleFiles(localeDir string) (files []localeFile, pending []string, err error) {
	paths, err := filepath.Glob(filepath.Join(localeDir, "*.lua"))
	if err != nil {
		return nil, nil, err
	}
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("no .lua locale files found in %s", localeDir)
	}
	sort.Strings(paths)
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, nil, err
		}
		keys, err := tokenKeys(string(raw))
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		files = append(files, localeFile{p, string(raw)})
		pending = append(pending, keys...)
	}
	return files, pending, nil
}

// PlanWriteBack finds the keys under the token region of the .lua files in
// localeDir that a release already shipped. It writes nothing; see Apply. Keys
// no release has shipped stay under the token, so running it again is safe.
// ignoreDeleted lists deleted reference files, relative to the repository root,
// that were never this one.
func PlanWriteBack(localeDir string, ignoreDeleted ...string) ([]Moved, error) {
	files, pending, err := readLocaleFiles(localeDir)
	if err != nil || len(pending) == 0 {
		return nil, err
	}
	tags, err := releaseTags(localeDir)
	if err != nil {
		return nil, err
	}
	contentAt, err := referenceAt(localeDir, ignoreDeleted)
	if err != nil {
		return nil, err
	}
	versions, err := releasedVersions(pending, tags, contentAt)
	if err != nil {
		return nil, err
	}
	var plan []Moved
	for _, f := range files {
		out, n, err := moveReleased(f.content, versions)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(f.path), err)
		}
		if n > 0 {
			plan = append(plan, Moved{File: f.path, Keys: n, content: out})
		}
	}
	return plan, nil
}

// Apply writes a plan from PlanWriteBack.
func Apply(plan []Moved) error {
	for _, m := range plan {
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
