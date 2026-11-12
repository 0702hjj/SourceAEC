// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const scratchRetention = time.Hour
const scratchMarker = "sourceaec scratch v1\n"

type scratchContextKey struct{}
type scratchLease struct {
	root string
	lock *os.File
}

func scratchPrefix() string { return fmt.Sprintf("sourceaec-scratch-v1-%d-", os.Getuid()) }

// The lease stays outside all sandbox mounts. SIGKILL releases its kernel lock;
// an active attempt remains protected even after the retention threshold.
func newScratch(ctx context.Context) (*scratchLease, error) {
	reclaimScratch(ctx, os.TempDir(), time.Now())
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp("", scratchPrefix())
	if err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(root, "lease"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		_ = os.RemoveAll(root)
		return nil, err
	}
	lease := &scratchLease{root: root, lock: lock}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		_, err = io.WriteString(lock, scratchMarker)
	}
	if err != nil {
		lease.close()
		return nil, err
	}
	return lease, nil
}
func (s *scratchLease) close() {
	// Keep the lock until the owned tree has gone, including on normal failure.
	_ = os.RemoveAll(s.root)
	_ = s.lock.Close()
}
func scratchTemp(ctx context.Context, prefix string) (string, error) {
	root, _ := ctx.Value(scratchContextKey{}).(string)
	return os.MkdirTemp(root, prefix)
}
func ownedScratch(info os.FileInfo, mode os.FileMode) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Getuid()) && info.Mode() == mode
}

// Best-effort, bounded discovery; never adopt legacy directories or follow a
// symlink. Persistent model products, caches and database state are out of scope.
func reclaimScratch(ctx context.Context, base string, now time.Time) {
	dir, err := os.Open(base)
	if err != nil {
		return
	}
	defer dir.Close()
	for scanned := 0; scanned < 4096 && ctx.Err() == nil; scanned += 128 {
		entries, readErr := dir.ReadDir(128)
		for _, entry := range entries {
			if ctx.Err() != nil {
				return
			}
			if !strings.HasPrefix(entry.Name(), scratchPrefix()) || !entry.IsDir() {
				continue
			}
			root := filepath.Join(base, entry.Name())
			info, err := os.Lstat(root)
			if err != nil || !ownedScratch(info, os.ModeDir|0700) || now.Sub(info.ModTime()) < scratchRetention {
				continue
			}
			reclaimScratchRoot(root)
		}
		if readErr != nil {
			return
		}
	}
}
func reclaimScratchRoot(root string) {
	fd, err := syscall.Open(filepath.Join(root, "lease"), syscall.O_RDWR|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return
	}
	lock := os.NewFile(uintptr(fd), "scratch lease")
	defer lock.Close()
	info, err := lock.Stat()
	if err != nil || !ownedScratch(info, 0600) || info.Size() != int64(len(scratchMarker)) {
		return
	}
	if syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return
	}
	marker, err := io.ReadAll(io.LimitReader(lock, int64(len(scratchMarker)+1)))
	if err != nil || string(marker) != scratchMarker {
		return
	}
	_ = os.RemoveAll(root)
}
