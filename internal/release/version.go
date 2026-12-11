package release

import (
	"fmt"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)$`)

// Version is a plain MAJOR.MINOR.PATCH version.
type Version struct{ Major, Minor, Patch int }

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Less reports whether v is older than o.
func (v Version) Less(o Version) bool {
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
	sort.Slice(versions, func(i, j int) bool { return versions[i].Less(versions[j]) })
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
