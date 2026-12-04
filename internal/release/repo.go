package release

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var scpRemoteRe = regexp.MustCompile(`^(?:[^/@]+@)?([^/:]+):([^/].*)$`)

// Repo is the web location of a repository, which release notes link into.
type Repo struct {
	// Host is the base URL, such as https://github.com.
	Host        string
	Owner, Name string
}

// ParseRepo reads a repository's web location from an https, ssh or scp-style
// remote URL. Any credentials in the URL are dropped.
func ParseRepo(remote string) (Repo, error) {
	remote = strings.TrimSpace(remote)
	scheme, host, path := "https", "", ""
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			// The parse error quotes the URL, which may carry a token.
			return Repo{}, fmt.Errorf("remote URL cannot be parsed")
		}
		host, path = u.Hostname(), u.Path
		if strings.HasPrefix(u.Scheme, "http") {
			scheme, host = u.Scheme, u.Host
		}
	} else if m := scpRemoteRe.FindStringSubmatch(remote); m != nil {
		host, path = m[1], m[2]
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	i := strings.LastIndex(path, "/")
	if host == "" || i <= 0 {
		return Repo{}, fmt.Errorf("remote URL does not name a host, owner and repository")
	}
	return Repo{Host: scheme + "://" + host, Owner: path[:i], Name: path[i+1:]}, nil
}

// OriginRepo returns the web location of the origin remote of the repository
// containing dir.
func OriginRepo(dir string) (Repo, error) {
	out, err := gitOutput(dir, "remote", "get-url", "origin")
	if err != nil {
		return Repo{}, err
	}
	return ParseRepo(out)
}

func (r Repo) url(parts ...string) string {
	return r.Host + "/" + strings.Join(parts, "/")
}

func (r Repo) compareURL(from, to string) string {
	return r.url(r.Owner, r.Name, "compare", from+"..."+to)
}

func (r Repo) commitURL(hash string) string { return r.url(r.Owner, r.Name, "commit", hash) }

func (r Repo) userURL(user string) string { return r.url(user) }

// issueURL links an issue; an empty owner or name means this repository's.
func (r Repo) issueURL(owner, name, issue string) string {
	if owner == "" {
		owner = r.Owner
	}
	if name == "" {
		name = r.Name
	}
	return r.url(owner, name, "issues", issue)
}

// CommitDate returns the committer date of ref, as YYYY-MM-DD in UTC.
func CommitDate(dir, ref string) (string, error) {
	out, err := gitOutput(dir, "log", "-1", "--format=%cI", "--end-of-options", ref, "--")
	if err != nil {
		return "", err
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(out))
	if err != nil {
		return "", fmt.Errorf("reading the commit date of %s: %w", ref, err)
	}
	return t.UTC().Format(time.DateOnly), nil
}
