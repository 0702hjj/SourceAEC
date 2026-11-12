// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSandboxScratchReclaimsOnlyExpiredUnlockedOwnedTrees(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	ctx := context.Background()
	now := time.Now()
	age := func(path string) {
		t.Helper()
		old := now.Add(-2 * scratchRetention)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	live, err := newScratch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer live.close()
	age(live.root)
	expired, err := newScratch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	expiredRoot := expired.root
	if err := expired.lock.Close(); err != nil {
		t.Fatal(err)
	}
	age(expiredRoot)
	fresh, err := newScratch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.close()
	if err := fresh.lock.Close(); err != nil {
		t.Fatal(err)
	}
	// An earlier admission may have collected the unlocked expired tree already.
	reclaimScratch(ctx, root, now)
	if _, err := os.Stat(expiredRoot); !os.IsNotExist(err) {
		t.Fatalf("expired orphan retained: %v", err)
	}
	for _, path := range []string{live.root, fresh.root} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("live/fresh tree removed: %v", err)
		}
	}
}

func TestSandboxScratchPreservesUnrecognizedAndSymlinkedTrees(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "keep"), []byte(scratchMarker), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sourceaec-run-legacy", scratchPrefix() + "missing", scratchPrefix() + "malformed", scratchPrefix() + "symlink-lock", scratchPrefix() + "wrong-mode"} {
		path := filepath.Join(root, name)
		if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		switch name {
		case scratchPrefix() + "malformed":
			if err := os.WriteFile(filepath.Join(path, "lease"), []byte(strings.Repeat("x", len(scratchMarker))), 0600); err != nil {
				t.Fatal(err)
			}
		case scratchPrefix() + "symlink-lock":
			if err := os.Symlink(filepath.Join(outside, "keep"), filepath.Join(path, "lease")); err != nil {
				t.Fatal(err)
			}
		case scratchPrefix() + "wrong-mode":
			if err := os.WriteFile(filepath.Join(path, "lease"), []byte(scratchMarker), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, 0755); err != nil {
				t.Fatal(err)
			}
		}
		old := time.Now().Add(-2 * scratchRetention)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, scratchPrefix()+"symlink-root")); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadDir(root)
	reclaimScratch(context.Background(), root, time.Now())
	after, _ := os.ReadDir(root)
	if len(before) != len(after) {
		t.Fatal("unrecognized scratch removed")
	}
	data, err := os.ReadFile(filepath.Join(outside, "keep"))
	if err != nil || string(data) != scratchMarker {
		t.Fatal("symlink target changed", err)
	}
}

func TestSandboxScratchGroupsAllAttemptAreasAndCleansOnClose(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	scratch, err := newScratch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), scratchContextKey{}, scratch.root)
	for _, prefix := range []string{"sourceaec-run-", "sourceaec-inputs-", "sourceaec-notebook-"} {
		path, err := scratchTemp(ctx, prefix)
		if err != nil || filepath.Dir(path) != scratch.root {
			t.Fatal("scratch escaped attempt", path, err)
		}
	}
	scratch.close()
	if _, err := os.Stat(scratch.root); !os.IsNotExist(err) {
		t.Fatal("normal cleanup retained attempt", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if lease, err := newScratch(canceled); err == nil || lease != nil {
		t.Fatal("canceled admission allocated scratch")
	}
}
