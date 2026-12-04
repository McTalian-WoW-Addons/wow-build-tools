package github

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// ErrIssueNotFound means the repository has no issue or pull request of that
// number.
var ErrIssueNotFound = errors.New("issue not found")

// releasedLabelColor and releasedLabelDescription describe a label that has to
// be created.
const (
	releasedLabelColor       = "ededed"
	releasedLabelDescription = "Included in a release"
)

// Label is a label on an issue or pull request.
type Label struct {
	Name string `json:"name"`
}

// PullRequest is a pull request associated with a commit.
type PullRequest struct {
	Number int    `json:"number"`
	Body   string `json:"body"`
	// MergedAt is empty for a pull request that is not merged.
	MergedAt string  `json:"merged_at"`
	Labels   []Label `json:"labels"`
	Base     struct {
		Repo struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"base"`
}

// Issue is an issue, or a pull request seen as one.
type Issue struct {
	Number int     `json:"number"`
	Labels []Label `json:"labels"`
	// PullRequest is set when the issue is a pull request.
	PullRequest *struct {
		MergedAt string `json:"merged_at"`
	} `json:"pull_request"`
}

// Comment is a comment on an issue or pull request.
type Comment struct {
	Body string `json:"body"`
}

// listAll reads every page of a list.
func listAll[T any](a ReleaseAPI, path string) ([]T, error) {
	const perPage = 100
	var all []T
	for page := 1; ; page++ {
		var items []T
		if _, err := a.do(http.MethodGet, fmt.Sprintf("%s?per_page=%d&page=%d", path, perPage, page), nil, http.StatusOK, &items); err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < perPage {
			return all, nil
		}
	}
}

func jsonBody(v any) (io.Reader, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal the request: %w", err)
	}
	return bytes.NewReader(data), nil
}

func (a ReleaseAPI) post(path string, payload any, want int) (int, error) {
	body, err := jsonBody(payload)
	if err != nil {
		return 0, err
	}
	var ignored json.RawMessage
	return a.do(http.MethodPost, path, body, want, &ignored)
}

// CommitPulls lists the pull requests associated with a commit.
func (a ReleaseAPI) CommitPulls(sha string) ([]PullRequest, error) {
	return listAll[PullRequest](a, "commits/"+url.PathEscape(sha)+"/pulls")
}

// FindIssue returns an issue or pull request, or ErrIssueNotFound.
func (a ReleaseAPI) FindIssue(number int) (*Issue, error) {
	issue := &Issue{}
	status, err := a.do(http.MethodGet, fmt.Sprintf("issues/%d", number), nil, http.StatusOK, issue)
	if status == http.StatusNotFound || status == http.StatusGone {
		return nil, ErrIssueNotFound
	}
	if err != nil {
		return nil, err
	}
	return issue, nil
}

// Comments lists the comments of an issue or pull request.
func (a ReleaseAPI) Comments(number int) ([]Comment, error) {
	return listAll[Comment](a, fmt.Sprintf("issues/%d/comments", number))
}

// CreateComment comments on an issue or pull request.
func (a ReleaseAPI) CreateComment(number int, body string) error {
	_, err := a.post(fmt.Sprintf("issues/%d/comments", number), Comment{Body: body}, http.StatusCreated)
	return err
}

// AddLabels adds labels to an issue or pull request, keeping the ones it has.
func (a ReleaseAPI) AddLabels(number int, labels []string) error {
	_, err := a.post(fmt.Sprintf("issues/%d/labels", number), map[string][]string{"labels": labels}, http.StatusOK)
	return err
}

// LabelExists reports whether the repository has a label.
func (a ReleaseAPI) LabelExists(name string) (bool, error) {
	var label Label
	status, err := a.do(http.MethodGet, "labels/"+url.PathEscape(name), nil, http.StatusOK, &label)
	if status == http.StatusNotFound {
		return false, nil
	}
	return err == nil, err
}

// CreateLabel creates a label; one that exists already is not an error.
func (a ReleaseAPI) CreateLabel(name string) error {
	status, err := a.post("labels", map[string]string{
		"name": name, "color": releasedLabelColor, "description": releasedLabelDescription,
	}, http.StatusCreated)
	if status == http.StatusUnprocessableEntity && strings.Contains(err.Error(), "already_exists") {
		return nil
	}
	return err
}
