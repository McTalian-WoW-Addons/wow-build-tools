package external

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/McTalian/wow-build-tools/internal/logger"
	"github.com/gofrs/flock"
)

// LockCache takes an exclusive lock on this external's cache directory, shared
// with other wbt processes and with other externals that use the same
// repository. Hold it while checking out and while reading the cache, and call
// the returned function to release it. The OS drops the lock if wbt is killed.
func (e *ExternalEntry) LockCache() (func(), error) {
	// A sibling file: the cache directory itself is cloned into and removed.
	path := e.RepoCacheDir + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), os.ModePerm); err != nil {
		return nil, fmt.Errorf("failed to create cache directory: %w", err)
	}

	lock := flock.New(path)
	locked, err := lock.TryLock()
	if err == nil && !locked {
		// Not on the external's log group, which only prints once it is done.
		logger.Info("Waiting for another build to finish with %s", e.RepoCacheDir)
		err = lock.Lock()
	}
	if err != nil {
		return nil, fmt.Errorf("failed to lock %s: %w", path, err)
	}

	return func() {
		if err := lock.Unlock(); err != nil {
			logger.Warn("Failed to unlock %s: %v", path, err)
		}
	}, nil
}
