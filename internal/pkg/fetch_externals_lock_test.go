package pkg

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/McTalian/wow-build-tools/internal/external"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFetchExternalsWaitsForTheCacheLock(t *testing.T) {
	source := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(source, "Lib.lua"), []byte("-- lib"), 0o644))
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"add", "Lib.lua"},
		{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-m", "init"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = source
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, out)
	}

	entry := &external.ExternalEntry{
		URL:          source,
		Tag:          "main",
		CheckoutType: "branch",
		EType:        external.Git,
		DestPath:     "Libs/Lib",
		RepoCacheDir: filepath.Join(t.TempDir(), "repo-cache"),
	}
	pkgMeta := &PkgMeta{Externals: map[string]*external.ExternalEntry{entry.DestPath: entry}}
	packageDir := t.TempDir()

	// Another build is using the cache.
	unlock, err := (&external.ExternalEntry{RepoCacheDir: entry.RepoCacheDir}).LockCache()
	require.NoError(t, err)

	done := make(chan error, 1)
	go func() { done <- pkgMeta.FetchExternals(packageDir, false, time.Hour) }()

	select {
	case <-done:
		unlock()
		t.Fatal("externals were fetched while another build held the cache lock")
	case <-time.After(300 * time.Millisecond):
	}
	assert.NoDirExists(t, entry.RepoCacheDir)

	unlock()
	require.NoError(t, <-done)
	assert.FileExists(t, filepath.Join(packageDir, "Libs", "Lib", "Lib.lua"))
}
