// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func TestSandboxCrashScratchRecovered(t *testing.T) {
	testSandboxCrashScratch(t, false)
}

func TestSandboxNotebookCrashScratchRecovered(t *testing.T) {
	testSandboxCrashScratch(t, true)
}

func testSandboxCrashScratch(t *testing.T, notebook bool) {
	t.Helper()
	s := nativeSandbox(t)
	if notebook {
		s = notebookSandbox(t)
	}
	if os.Getenv("SOURCEAEC_SCRATCH_CRASH_CHILD") == "1" {
		metadata := "# /// script\n# dependencies = []\n"
		ctx := context.Background()
		if notebook {
			metadata += "# [tool.sourceaec.notebook]\n# adapter = \"simplecadapi-v1\"\n# notebooks = [\"skill-work/part.py\"]\n"
			ctx = context.WithValue(ctx, inputContextKey{}, map[string]string{"skill-work/part.py": base64.StdEncoding.EncodeToString([]byte(notebookModel))})
		}
		_, err := s.Run(ctx, metadata+"# ///\nimport time\nopen('/work/synthetic-ready', 'w').write('ready')\ntime.sleep(60)\n", "ifc")
		t.Fatalf("crash child returned: %v", err)
	}
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	var output bytes.Buffer
	cmd := exec.Command(os.Args[0], "-test.run=^"+regexp.QuoteMeta(t.Name())+"$", "-test.v")
	cmd.Env = append(os.Environ(), "SOURCEAEC_SCRATCH_CRASH_CHILD=1")
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	deadline := time.NewTimer(15 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	ready := false
	for !ready {
		_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err == nil && entry.Name() == "synthetic-ready" {
				ready = true
			}
			return nil
		})
		if ready {
			break
		}
		select {
		case <-ticker.C:
		case <-deadline.C:
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			waited = true
			t.Fatalf("sandbox did not reach crash boundary: %s", output.String())
		}
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	waited = true
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) == 0 {
		t.Fatalf("no owned scratch after SIGKILL: %v", err)
	}
	old := time.Now().Add(-2 * time.Hour)
	for _, entry := range entries {
		if err := os.Chtimes(filepath.Join(root, entry.Name()), old, old); err != nil {
			t.Fatal(err)
		}
	}
	script := "# /// script\n# dependencies = []\n# ///\nimport sys\nopen(sys.argv[1], 'w').write(" + pythonLiteral(string(fixtureIFC("recovered"))) + ")\n"
	if _, err := s.Run(context.Background(), script, "ifc"); err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if _, err := os.Lstat(filepath.Join(root, entry.Name())); !os.IsNotExist(err) {
			t.Errorf("expired scratch survives next successful run after SIGKILL: %s (%v)", entry.Name(), err)
		}
	}
}
