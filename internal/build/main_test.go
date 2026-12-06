package build

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/McTalian/wow-build-tools/internal/config"
)

// TestMain points the home directory at a throwaway one so the externals
// cache (~/.wow-build-tools/.cache/externals) is private to this test run.
// Sharing the user's cache between runs from different worktrees lets two
// runs operate on the same SVN working copy at once, which fails with a
// locked working copy (svn E155004/E155037).
var testHome string

func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "wbt-build-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not create a test home directory:", err)
		os.Exit(1)
	}
	testHome = home
	// Under GitHub Actions the cache lives in RUNNER_TEMP, not the home dir.
	for _, key := range []string{"HOME", "USERPROFILE", "RUNNER_TEMP"} {
		if key == "RUNNER_TEMP" && os.Getenv(key) == "" {
			continue
		}
		if err := os.Setenv(key, home); err != nil {
			fmt.Fprintln(os.Stderr, "could not set", key+":", err)
			os.Exit(1)
		}
	}

	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

func TestExternalsCacheIsPrivateToTheTestRun(t *testing.T) {
	cache, err := config.GetExternalsCache()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(cache, testHome) {
		t.Errorf("externals cache %q is outside the test home %q, so test runs share it", cache, testHome)
	}
}
