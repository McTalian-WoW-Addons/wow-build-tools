package external

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeSvn puts an `svn` on PATH that reports a locked working copy until
// `svn cleanup` has run. With stuck set, cleanup does not help. It returns the
// subcommands that were run.
func fakeSvn(t *testing.T, code string, stuck bool) func() []string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake svn is a shell script")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	cleaned := filepath.Join(dir, "cleaned")
	if stuck {
		cleaned = filepath.Join(dir, "missing", "cleaned")
	}
	script := `#!/bin/sh
echo "$1" >> "` + calls + `"
if [ "$1" = cleanup ]; then touch "` + cleaned + `" 2>/dev/null; exit 0; fi
if [ ! -e "` + cleaned + `" ]; then echo "svn: ` + code + `: locked"; exit 1; fi
if [ "$1" = checkout ]; then for last; do :; done; mkdir -p "$last"; fi
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "svn"), []byte(script), 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return func() []string {
		data, err := os.ReadFile(calls)
		require.NoError(t, err)
		return strings.Fields(string(data))
	}
}

func svnCheckout(url, cacheDir string) error {
	s, err := NewSvnExternal(&ExternalEntry{
		URL:          url,
		EType:        Svn,
		DestPath:     "Libs/Test",
		RepoCacheDir: cacheDir,
		LogGroup:     logger.NewUnbufferedLogGroup("test"),
	}, true, time.Hour)
	if err != nil {
		return err
	}
	return s.Checkout()
}

func TestSvnExternal_RecoversFromLockedWorkingCopy(t *testing.T) {
	for _, code := range []string{"E155004", "E155037"} {
		t.Run("checkout "+code, func(t *testing.T) {
			calls := fakeSvn(t, code, false)

			require.NoError(t, svnCheckout("file:///repo/trunk", filepath.Join(t.TempDir(), "cache")))

			assert.Equal(t, []string{"checkout", "cleanup", "checkout"}, calls())
		})
	}

	t.Run("update", func(t *testing.T) {
		calls := fakeSvn(t, "E155037", false)
		cacheDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(cacheDir, ".lastUpdated_trunk"), []byte("2000-01-01T00:00:00Z"), 0o644))
		s, err := NewSvnExternal(&ExternalEntry{
			URL: "file:///repo/trunk", EType: Svn, RepoCacheDir: cacheDir,
			LogGroup: logger.NewUnbufferedLogGroup("test"),
		}, false, time.Hour)
		require.NoError(t, err)

		require.NoError(t, s.Checkout())

		assert.Equal(t, []string{"update", "cleanup", "update"}, calls())
	})

	t.Run("gives up when cleanup does not help", func(t *testing.T) {
		calls := fakeSvn(t, "E155004", true)

		err := svnCheckout("file:///repo/trunk", filepath.Join(t.TempDir(), "cache"))

		assert.ErrorContains(t, err, "E155004")
		assert.Equal(t, []string{"checkout", "cleanup", "checkout"}, calls())
	})
}

// localSvnRepo creates a repository with some files and returns its trunk URL.
func localSvnRepo(t *testing.T) string {
	t.Helper()
	for _, tool := range []string{"svn", "svnadmin"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	files := filepath.Join(root, "files")
	require.NoError(t, os.Mkdir(files, 0o755))
	for i := range 50 {
		name := filepath.Join(files, "file"+string(rune('A'+i%26))+string(rune('a'+i/26))+".lua")
		require.NoError(t, os.WriteFile(name, []byte("-- lib\n"), 0o644))
	}
	url := "file://" + filepath.ToSlash(repo) + "/trunk"
	for _, args := range [][]string{
		{"svnadmin", "create", repo},
		{"svn", "import", "-q", "-m", "init", files, url},
	} {
		out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
		require.NoError(t, err, "%v: %s", args, out)
	}
	return url
}

func TestSvnExternal_RecoversFromStaleLock(t *testing.T) {
	url := localSvnRepo(t)
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 is not installed")
	}
	cacheDir := filepath.Join(t.TempDir(), "cache")
	require.NoError(t, svnCheckout(url, cacheDir))
	// What a killed svn leaves behind: a write lock on the working copy root.
	out, err := exec.Command("sqlite3", filepath.Join(cacheDir, ".svn", "wc.db"),
		"INSERT INTO WC_LOCK VALUES (1, '', -1)").CombinedOutput()
	require.NoError(t, err, "%s", out)

	require.NoError(t, svnCheckout(url, cacheDir))
}

func TestSvnExternal_ConcurrentCheckoutsShareACache(t *testing.T) {
	url := localSvnRepo(t)
	cacheDir := filepath.Join(t.TempDir(), "cache")

	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() {
			unlock, err := (&ExternalEntry{RepoCacheDir: cacheDir}).LockCache()
			if err != nil {
				errs[i] = err
				return
			}
			defer unlock()
			errs[i] = svnCheckout(url, cacheDir)
		})
	}
	wg.Wait()

	for _, err := range errs {
		assert.NoError(t, err)
	}
}
