package external

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLockCache(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "externals", "repo")
	entry := &ExternalEntry{RepoCacheDir: cacheDir}

	unlock, err := entry.LockCache()
	require.NoError(t, err)
	// The lock must not create the cache directory: a clone expects it to be absent.
	assert.NoDirExists(t, cacheDir)

	other, err := (&ExternalEntry{RepoCacheDir: cacheDir + "-other"}).LockCache()
	require.NoError(t, err, "a different cache directory is not blocked")
	other()

	acquired := make(chan func(), 1)
	go func() {
		second, err := entry.LockCache()
		if err == nil {
			acquired <- second
		}
	}()
	select {
	case <-acquired:
		t.Fatal("two holders of the same cache lock")
	case <-time.After(200 * time.Millisecond):
	}

	unlock()
	select {
	case second := <-acquired:
		second()
	case <-time.After(5 * time.Second):
		t.Fatal("the lock was not released")
	}
}
