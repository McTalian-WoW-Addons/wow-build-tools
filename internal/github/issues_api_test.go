package github

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReleaseAPIListsEveryPage(t *testing.T) {
	api := releaseAPI(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/repos/o/r/issues/1/comments", r.URL.Path)
		if r.URL.Query().Get("page") == "1" {
			_, _ = w.Write([]byte("[" + strings.Repeat(`{"body":"a"},`, 99) + `{"body":"a"}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"body":"b"}]`))
	})
	comments, err := api.Comments(1)
	require.NoError(t, err)
	assert.Len(t, comments, 101)
}

func TestReleaseAPILabels(t *testing.T) {
	api := releaseAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			assert.Equal(t, "/repos/o/r/labels/on%20@x%2Fy", r.URL.EscapedPath())
			w.WriteHeader(http.StatusNotFound)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.WriteHeader(http.StatusUnprocessableEntity)
		if strings.Contains(string(body), `"taken"`) {
			_, _ = w.Write([]byte(`{"errors":[{"code":"already_exists"}]}`))
		}
	})
	exists, err := api.LabelExists("on @x/y")
	require.NoError(t, err)
	assert.False(t, exists)
	assert.NoError(t, api.CreateLabel("taken"))
	assert.ErrorContains(t, api.CreateLabel("bad"), "422")
}

func TestReleaseAPIMissingIssue(t *testing.T) {
	api := releaseAPI(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusGone) })
	_, err := api.FindIssue(1)
	assert.ErrorIs(t, err, ErrIssueNotFound)
}
