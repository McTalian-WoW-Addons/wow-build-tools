package github

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// errorBodyLimit bounds how much of an error response is quoted.
const errorBodyLimit = 2048

// ReleaseAPI manages one repository's releases with an explicit token, for
// callers that do not authenticate with GITHUB_OAUTH.
type ReleaseAPI struct {
	// BaseURL is the REST API root, such as https://api.github.com; empty means
	// that.
	BaseURL string
	Token   string
	// Slug is owner/name.
	Slug string
}

func (a ReleaseAPI) url(path string) string {
	base := a.BaseURL
	if base == "" {
		base = githubApiUrl
	}
	return fmt.Sprintf("%s/repos/%s/%s", strings.TrimSuffix(base, "/"), a.Slug, path)
}

// do sends a request and decodes a response with the wanted status into out.
// Any other status is returned with an error quoting the response.
func (a ReleaseAPI) do(method, path string, body io.Reader, want int, out any) (int, error) {
	req, err := http.NewRequest(method, a.url(path), body)
	if err != nil {
		return 0, fmt.Errorf("failed to create request: %w", err)
	}
	addAcceptHeader(req)
	req.Header.Add("Authorization", "token "+a.Token)

	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != want {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, errorBodyLimit))
		return resp.StatusCode, fmt.Errorf("%s %s: GitHub answered %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(detail)))
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return resp.StatusCode, fmt.Errorf("%s %s: failed to decode the response: %w", method, path, err)
	}
	return resp.StatusCode, nil
}

// FindRelease returns the release of a tag, drafts included, or
// ErrReleaseNotFound. GitHub's lookup by tag leaves drafts out, so those are
// looked for among the 100 newest releases.
func (a ReleaseAPI) FindRelease(tag string) (*GitHubRelease, error) {
	release := &GitHubRelease{}
	status, err := a.do(http.MethodGet, "releases/tags/"+url.PathEscape(tag), nil, http.StatusOK, release)
	if err == nil {
		release.Slug = a.Slug
		return release, nil
	}
	if status != http.StatusNotFound {
		return nil, err
	}
	var recent []GitHubRelease
	if _, err := a.do(http.MethodGet, "releases?per_page=100", nil, http.StatusOK, &recent); err != nil {
		return nil, err
	}
	for _, r := range recent {
		if r.TagName == tag {
			r.Slug = a.Slug
			return &r, nil
		}
	}
	return nil, ErrReleaseNotFound
}

// CreateRelease creates a release.
func (a ReleaseAPI) CreateRelease(payload GitHubReleasePayload) (*GitHubRelease, error) {
	release := &GitHubRelease{GitHubReleasePayload: payload, Slug: a.Slug}
	body, err := release.getPayload()
	if err != nil {
		return nil, err
	}
	if _, err := a.do(http.MethodPost, "releases", body, http.StatusCreated, release); err != nil {
		return nil, err
	}
	release.Slug = a.Slug
	return release, nil
}

// PublishRelease publishes a draft release, leaving its name and notes alone.
// GitHub picks the latest release by date and version, so that finishing an old
// draft does not displace a newer release.
func (a ReleaseAPI) PublishRelease(id int) (*GitHubRelease, error) {
	release := &GitHubRelease{}
	body := strings.NewReader(`{"draft":false,"make_latest":"legacy"}`)
	if _, err := a.do(http.MethodPatch, fmt.Sprintf("releases/%d", id), body, http.StatusOK, release); err != nil {
		return nil, err
	}
	release.Slug = a.Slug
	return release, nil
}

// assetLimit bounds how much of an asset is downloaded.
const assetLimit = 1 << 20

// AssetContents downloads a small release asset, such as release.json, which
// drafts serve only through the API.
func (a ReleaseAPI) AssetContents(id int) ([]byte, error) {
	path := fmt.Sprintf("releases/assets/%d", id)
	req, err := http.NewRequest(http.MethodGet, a.url(path), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Add("Accept", "application/octet-stream")
	req.Header.Add("Authorization", "token "+a.Token)

	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: GitHub answered %d", path, resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, assetLimit))
}
