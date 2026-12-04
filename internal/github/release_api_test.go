package github

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func releaseAPI(t *testing.T, handler http.HandlerFunc) ReleaseAPI {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return ReleaseAPI{BaseURL: server.URL + "/", Token: "tok", Slug: "o/r"}
}

func TestReleaseAPIFindRelease(t *testing.T) {
	api := releaseAPI(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "token tok", r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/repos/o/r/releases/tags/v1.0.0":
			_, _ = w.Write([]byte(`{"id":1,"tag_name":"v1.0.0","html_url":"u"}`))
		case "/repos/o/r/releases":
			_, _ = w.Write([]byte(`[{"id":2,"tag_name":"v2.0.0","draft":true}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	published, err := api.FindRelease("v1.0.0")
	require.NoError(t, err)
	assert.Equal(t, "u", published.HtmlUrl)
	draft, err := api.FindRelease("v2.0.0")
	require.NoError(t, err)
	assert.True(t, draft.Draft)
	_, err = api.FindRelease("v3.0.0")
	assert.ErrorIs(t, err, ErrReleaseNotFound)
}

func TestReleaseAPIErrors(t *testing.T) {
	api := releaseAPI(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"no"}`))
	})
	_, err := api.FindRelease("v1.0.0")
	assert.ErrorContains(t, err, `GitHub answered 403: {"message":"no"}`)
	_, err = api.CreateRelease(GitHubReleasePayload{TagName: "v1.0.0"})
	assert.ErrorContains(t, err, "403")
}

func TestReleaseAPICreateRelease(t *testing.T) {
	api := releaseAPI(t, func(w http.ResponseWriter, r *http.Request) {
		var got map[string]any
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&got))
		assert.Equal(t, "main", got["target_commitish"])
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":3,"tag_name":"v1.0.0"}`))
	})
	created, err := api.CreateRelease(GitHubReleasePayload{TagName: "v1.0.0", TargetCommitish: "main"})
	require.NoError(t, err)
	assert.Equal(t, 3, created.Id)
	assert.Equal(t, "o/r", created.Slug)
}
