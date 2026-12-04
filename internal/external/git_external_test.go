package external

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createBranchFixture builds a local git repo with a default branch and a
// non-default branch that contains a distinct file, mimicking a remote.
func createBranchFixture(t *testing.T, nonDefaultBranch string) (sourceDir string, featureHash plumbing.Hash) {
	t.Helper()

	sourceDir = t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = sourceDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)
	}

	run("init", "-b", "main")
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "main.txt"), []byte("main"), 0644))
	run("add", "main.txt")
	run("commit", "-m", "main commit")

	run("checkout", "-b", nonDefaultBranch)
	require.NoError(t, os.WriteFile(filepath.Join(sourceDir, "feature.txt"), []byte("feature"), 0644))
	run("add", "feature.txt")
	run("commit", "-m", "feature commit")

	repo, err := git.PlainOpen(sourceDir)
	require.NoError(t, err)
	ref, err := repo.Reference(plumbing.NewBranchReferenceName(nonDefaultBranch), true)
	require.NoError(t, err)
	featureHash = ref.Hash()

	// Leave HEAD on main so PlainClone treats main as the default branch.
	run("checkout", "main")
	return sourceDir, featureHash
}

func TestGitExternal_Checkout_NonDefaultBranch(t *testing.T) {
	const branch = "feat/some-feature-branch"
	sourceDir, featureHash := createBranchFixture(t, branch)

	// RepoCacheDir must not exist yet; Checkout clones into it.
	cacheDir := filepath.Join(t.TempDir(), "repo-cache")
	destDir := t.TempDir()
	log := logger.NewUnbufferedLogGroup("test")

	entry := &ExternalEntry{
		URL:          sourceDir,
		Tag:          branch,
		CheckoutType: "branch",
		EType:        Git,
		DestPath:     destDir,
		LogGroup:     log,
		RepoCacheDir: cacheDir,
	}

	gE, err := NewGitExternal(entry, true, time.Hour)
	require.NoError(t, err)

	err = gE.Checkout()
	require.NoError(t, err, "non-default branch checkout should succeed")

	// Worktree should be at the feature tip (detached HEAD by hash).
	repo, err := git.PlainOpen(cacheDir)
	require.NoError(t, err)
	head, err := repo.Head()
	require.NoError(t, err)
	assert.Equal(t, featureHash, head.Hash())

	featurePath := filepath.Join(cacheDir, "feature.txt")
	data, err := os.ReadFile(featurePath)
	require.NoError(t, err)
	assert.Equal(t, "feature", string(data))
}

func TestGitExternal_Checkout_DefaultBranch(t *testing.T) {
	sourceDir, _ := createBranchFixture(t, "feat/other")

	cacheDir := filepath.Join(t.TempDir(), "repo-cache")
	destDir := t.TempDir()
	log := logger.NewUnbufferedLogGroup("test")

	entry := &ExternalEntry{
		URL:          sourceDir,
		Tag:          "main",
		CheckoutType: "branch",
		EType:        Git,
		DestPath:     destDir,
		LogGroup:     log,
		RepoCacheDir: cacheDir,
	}

	gE, err := NewGitExternal(entry, true, time.Hour)
	require.NoError(t, err)

	err = gE.Checkout()
	require.NoError(t, err, "default branch checkout should still succeed")

	mainPath := filepath.Join(cacheDir, "main.txt")
	data, err := os.ReadFile(mainPath)
	require.NoError(t, err)
	assert.Equal(t, "main", string(data))

	_, err = os.Stat(filepath.Join(cacheDir, "feature.txt"))
	assert.True(t, os.IsNotExist(err), "feature file should not be present on main")
}

// A cached repo is refreshed with repo.Fetch, which only moves
// refs/remotes/origin/*. A second Checkout of the default branch must still
// land on the new tip, not on the local branch PlainClone created.
func TestGitExternal_Checkout_DefaultBranchAfterCacheRefresh(t *testing.T) {
	sourceDir, _ := createBranchFixture(t, "feat/other")

	cacheDir := filepath.Join(t.TempDir(), "repo-cache")
	log := logger.NewUnbufferedLogGroup("test")
	checkout := func() {
		t.Helper()
		entry := &ExternalEntry{
			URL:          sourceDir,
			Tag:          "main",
			CheckoutType: "branch",
			EType:        Git,
			DestPath:     t.TempDir(),
			LogGroup:     log,
			RepoCacheDir: cacheDir,
		}
		gE, err := NewGitExternal(entry, true, time.Hour)
		require.NoError(t, err)
		require.NoError(t, gE.Checkout())
	}

	checkout()

	// Push a new commit to main in the "remote".
	cmd := exec.Command("git", "commit", "--allow-empty", "-m", "second main commit")
	cmd.Dir = sourceDir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git commit: %s", out)
	source, err := git.PlainOpen(sourceDir)
	require.NoError(t, err)
	newTip, err := source.Reference(plumbing.NewBranchReferenceName("main"), true)
	require.NoError(t, err)

	checkout()

	repo, err := git.PlainOpen(cacheDir)
	require.NoError(t, err)
	head, err := repo.Head()
	require.NoError(t, err)
	assert.Equal(t, newTip.Hash(), head.Hash(), "second checkout should use the fetched main tip")
}

// A plain external (no branch, tag or commit) follows the default branch. As
// with an explicit branch, a refreshed cache must land on the fetched tip, not
// on the local branch PlainClone created (#298).
func TestGitExternal_Checkout_PlainExternalAfterCacheRefresh(t *testing.T) {
	sourceDir, _ := createBranchFixture(t, "feat/other")

	cacheDir := filepath.Join(t.TempDir(), "repo-cache")
	log := logger.NewUnbufferedLogGroup("test")
	checkout := func() {
		t.Helper()
		entry := &ExternalEntry{
			URL:          sourceDir,
			EType:        Git,
			DestPath:     t.TempDir(),
			LogGroup:     log,
			RepoCacheDir: cacheDir,
		}
		gE, err := NewGitExternal(entry, true, time.Hour)
		require.NoError(t, err)
		require.NoError(t, gE.Checkout())
	}

	checkout()

	// Push a new commit to main in the "remote".
	cmd := exec.Command("git", "commit", "--allow-empty", "-m", "second main commit")
	cmd.Dir = sourceDir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test",
		"GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git commit: %s", out)
	source, err := git.PlainOpen(sourceDir)
	require.NoError(t, err)
	newTip, err := source.Reference(plumbing.NewBranchReferenceName("main"), true)
	require.NoError(t, err)

	checkout()

	repo, err := git.PlainOpen(cacheDir)
	require.NoError(t, err)
	head, err := repo.Head()
	require.NoError(t, err)
	assert.Equal(t, newTip.Hash(), head.Hash(), "second checkout should use the fetched default branch tip")
	// HEAD must stay on the branch: the default branch is read from it, so a
	// detached HEAD would break the next refresh.
	assert.Equal(t, plumbing.NewBranchReferenceName("main"), head.Name())
}

func TestResolveBranchTip(t *testing.T) {
	const branch = "feat/slash-branch"
	sourceDir, featureHash := createBranchFixture(t, branch)

	// Clone into a cache the same way Checkout does: only default branch is local.
	cacheDir := t.TempDir()
	repo, err := git.PlainClone(cacheDir, false, &git.CloneOptions{URL: sourceDir})
	require.NoError(t, err)

	t.Run("default branch", func(t *testing.T) {
		hash, err := resolveBranchTip(repo, "main")
		require.NoError(t, err)
		ref, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", "main"), true)
		require.NoError(t, err)
		assert.Equal(t, ref.Hash(), hash)
	})

	t.Run("remote-tracking ref preferred over a stale local branch", func(t *testing.T) {
		// Point local main somewhere else; the remote-tracking ref must win.
		stale := plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), featureHash)
		require.NoError(t, repo.Storer.SetReference(stale))
		hash, err := resolveBranchTip(repo, "main")
		require.NoError(t, err)
		ref, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", "main"), true)
		require.NoError(t, err)
		assert.Equal(t, ref.Hash(), hash)
		assert.NotEqual(t, featureHash, hash)
	})

	t.Run("remote non-default branch", func(t *testing.T) {
		// Confirm local branch ref is missing (the bug precondition).
		_, err := repo.Reference(plumbing.NewBranchReferenceName(branch), true)
		require.Error(t, err)

		hash, err := resolveBranchTip(repo, branch)
		require.NoError(t, err)
		assert.Equal(t, featureHash, hash)
	})

	t.Run("missing branch", func(t *testing.T) {
		_, err := resolveBranchTip(repo, "does-not-exist")
		require.Error(t, err)
	})
}
