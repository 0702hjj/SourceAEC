// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"strings"
	"testing"
)

// The external notebook runtime keeps the key that signs its cache entries in
// the XDG state directory. The sandbox must point that directory at the first
// declared root, so the key travels inside the model-scoped cache package and
// a restored cell still verifies in a fresh sandbox.
func TestNotebookStateHomeIsDeclaredRoot(t *testing.T) {
	policy, err := notebookDeclaration(notebookWrapper)
	if err != nil {
		t.Fatal(err)
	}
	attempt := &notebookAttempt{policy: policy, root: "/private/attempt"}
	args := attempt.mounts()
	state := envValue(t, args, "XDG_STATE_HOME")
	if state != "/inputs/skill-work/__marimo__" {
		t.Fatal("notebook state home is not the first declared root", state)
	}
	// The state home must be a writable private copy of a declared root, not a
	// user input path and never a path of the host attempt directory.
	mounted := map[string]bool{}
	for index := 0; index < len(args); index++ {
		if args[index] == "--bind" && index+2 < len(args) && args[index+2] == "/inputs/skill-work/__marimo__" {
			mounted[args[index+2]] = true
		}
	}
	if !mounted[state] {
		t.Fatal("notebook state home is not a mounted declared root", state)
	}
	if strings.Contains(state, attempt.root) || strings.Contains(state, "part.py") {
		t.Fatal("notebook state home leaves the declared root", state)
	}
	if envValue(t, args, "SOURCEAEC_NOTEBOOK_REPORT") != "/work/notebook-report.json" {
		t.Fatal("notebook report environment changed")
	}
}

// Several declared directories keep one state home: the first root of the
// sorted set, so the key location does not depend on the declaration order.
func TestNotebookStateHomeIsDeterministic(t *testing.T) {
	sources := []string{
		`# /// script
# [tool.sourceaec.notebook]
# adapter = "simplecadapi-v1"
# notebooks = ["skill-work/two/part.py", "skill-work/one/part.py"]
# reuse = "declared"
# ///
`,
		`# /// script
# [tool.sourceaec.notebook]
# adapter = "simplecadapi-v1"
# notebooks = ["skill-work/one/part.py", "skill-work/two/part.py"]
# reuse = "declared"
# ///
`,
	}
	for _, source := range sources {
		policy, err := notebookDeclaration(source)
		if err != nil {
			t.Fatal(err)
		}
		attempt := &notebookAttempt{policy: policy, root: "/private/attempt"}
		if state := envValue(t, attempt.mounts(), "XDG_STATE_HOME"); state != "/inputs/skill-work/one/__marimo__" {
			t.Fatal("notebook state home depends on the declaration order", state)
		}
	}
}

func envValue(t *testing.T, args []string, name string) string {
	t.Helper()
	for index := 0; index+2 < len(args); index++ {
		if args[index] == "--setenv" && args[index+1] == name {
			return args[index+2]
		}
	}
	t.Fatal("sandbox environment is missing " + name)
	return ""
}
