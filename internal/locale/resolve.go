// Package locale resolves the placeholder locale region ("--#region next")
// to the version that is pending release.
package locale

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// PlaceholderRegion is the region name authors use for keys that have not been
// assigned a release version yet.
const PlaceholderRegion = "next"

var (
	regionStartRe = regexp.MustCompile(`^--#region\s+(\S+)\s*$`)
	regionEndRe   = regexp.MustCompile(`^--#endregion\b`)
	semverRe      = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)
)

// Version is a plain MAJOR.MINOR.PATCH version.
type Version struct{ Major, Minor, Patch int }

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

func (v Version) less(o Version) bool {
	if v.Major != o.Major {
		return v.Major < o.Major
	}
	if v.Minor != o.Minor {
		return v.Minor < o.Minor
	}
	return v.Patch < o.Patch
}

// ParseVersion parses "1.2.3" or "v1.2.3".
func ParseVersion(s string) (Version, error) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Version{}, fmt.Errorf("%q is not a MAJOR.MINOR.PATCH version", s)
	}
	var n [3]int
	for i := range n {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	return Version{n[0], n[1], n[2]}, nil
}

// Bump returns the version after applying a bump level (major, minor, patch).
func (v Version) Bump(level string) (Version, error) {
	switch level {
	case "major":
		return Version{v.Major + 1, 0, 0}, nil
	case "minor":
		return Version{v.Major, v.Minor + 1, 0}, nil
	case "patch":
		return Version{v.Major, v.Minor, v.Patch + 1}, nil
	}
	return Version{}, fmt.Errorf("invalid bump %q: must be major, minor or patch", level)
}

// LatestTag returns the highest MAJOR.MINOR.PATCH tag (optionally "v"-prefixed)
// in the git repository containing dir.
func LatestTag(dir string) (Version, error) {
	cmd := exec.Command("git", "-C", dir, "tag", "--list")
	out, err := cmd.Output()
	if err != nil {
		return Version{}, fmt.Errorf("listing git tags in %s: %w", dir, err)
	}
	var versions []Version
	for _, line := range strings.Split(string(out), "\n") {
		if v, err := ParseVersion(line); err == nil {
			versions = append(versions, v)
		}
	}
	if len(versions) == 0 {
		return Version{}, fmt.Errorf("no MAJOR.MINOR.PATCH git tags found in %s; pass --tag", dir)
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i].less(versions[j]) })
	return versions[len(versions)-1], nil
}

// PendingVersion computes latest tag + bump. tagOverride, when non-empty,
// replaces the git lookup.
func PendingVersion(dir, bump, tagOverride string) (Version, error) {
	var base Version
	var err error
	if tagOverride != "" {
		base, err = ParseVersion(tagOverride)
	} else {
		base, err = LatestTag(dir)
	}
	if err != nil {
		return Version{}, err
	}
	return base.Bump(bump)
}

type region struct {
	name       string
	start, end int // line indexes of the start and end markers
}

func findRegions(lines []string) []region {
	var regions []region
	cur := -1
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		if m := regionStartRe.FindStringSubmatch(l); m != nil {
			regions = append(regions, region{name: m[1], start: i, end: -1})
			cur = len(regions) - 1
		} else if regionEndRe.MatchString(l) && cur >= 0 && regions[cur].end < 0 {
			regions[cur].end = i
		}
	}
	return regions
}

func body(lines []string, r region) []string {
	var out []string
	for _, l := range lines[r.start+1 : r.end] {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// resolveContent rewrites the placeholder region in a single file's content.
// It returns the new content and whether anything changed.
func resolveContent(content string, v Version) (string, bool, error) {
	lines := strings.Split(content, "\n")
	regions := findRegions(lines)
	var next *region
	var existing *region
	for i := range regions {
		r := &regions[i]
		if r.end < 0 {
			if r.name == PlaceholderRegion {
				return "", false, fmt.Errorf("region %q has no matching --#endregion", PlaceholderRegion)
			}
			continue
		}
		switch r.name {
		case PlaceholderRegion:
			if next != nil {
				return "", false, fmt.Errorf("multiple %q regions", PlaceholderRegion)
			}
			next = r
		case v.String():
			existing = r
		}
	}
	if next == nil {
		return content, false, nil
	}
	if existing == nil {
		eol := ""
		if strings.HasSuffix(lines[next.start], "\r") {
			eol = "\r"
		}
		lines[next.start] = "--#region " + v.String() + eol
		return strings.Join(lines, "\n"), true, nil
	}
	if !equal(body(lines, *next), body(lines, *existing)) {
		return "", false, fmt.Errorf("a region for %s already exists with different content than %q", v, PlaceholderRegion)
	}
	// Identical content: drop the placeholder region (and one trailing blank line).
	end := next.end + 1
	if end < len(lines) && strings.TrimSpace(lines[end]) == "" {
		end++
	}
	lines = append(lines[:next.start], lines[end:]...)
	return strings.Join(lines, "\n"), true, nil
}

// Result describes the outcome for one file.
type Result struct {
	File    string
	Changed bool
}

// Resolve rewrites "--#region next" to the pending version in every .lua file
// directly inside localeDir. All files are validated before any is written, so
// a refusal leaves the directory untouched.
func Resolve(localeDir string, v Version) ([]Result, error) {
	paths, err := filepath.Glob(filepath.Join(localeDir, "*.lua"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no .lua locale files found in %s", localeDir)
	}
	sort.Strings(paths)
	type pending struct {
		path, content string
		mode          os.FileMode
	}
	var writes []pending
	var results []Result
	var problems []string
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		out, changed, err := resolveContent(string(raw), v)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", filepath.Base(p), err))
			continue
		}
		results = append(results, Result{File: p, Changed: changed})
		if changed {
			info, err := os.Stat(p)
			if err != nil {
				return nil, err
			}
			writes = append(writes, pending{p, out, info.Mode()})
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("refusing to resolve to %s:\n  %s", v, strings.Join(problems, "\n  "))
	}
	for _, w := range writes {
		if err := os.WriteFile(w.path, []byte(w.content), w.mode); err != nil {
			return nil, err
		}
	}
	return results, nil
}
