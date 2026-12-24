// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"encoding/base64"
	"strings"
	"testing"
)

// Synthetic wrapper metadata for the incremental adapter. The body is not
// executed here; the adapter only reads its declaration.
const notebookV2Declaration = `# /// script
# dependencies = []
# [tool.sourceaec.notebook]
# adapter = "simplecadapi-v2"
# notebooks = ["skill-work/part.py"]
# reuse = "declared"
# ///
PARAMS = {}
`

func notebookAdapterInputs(notebook, module string) map[string]string {
	return map[string]string{
		"skill-work/part.py": base64.StdEncoding.EncodeToString([]byte(notebook)),
		"skill-work/dims.py": base64.StdEncoding.EncodeToString([]byte(module)),
	}
}

// The v2 adapter leaves the wrapper source and the other project inputs out
// of the compatibility identity: the package is restored and the external
// SDK's per-cell dependency digests decide which cells survive the change.
func TestNotebookAdapterV2IdentityIgnoresWrapperAndProjectInputs(t *testing.T) {
	policy, err := notebookDeclaration(notebookV2Declaration)
	if err != nil {
		t.Fatal(err)
	}
	if policy.Adapter != notebookAdapterV2 {
		t.Fatal("unexpected adapter", policy.Adapter)
	}
	inputs := notebookAdapterInputs("width = 20.0\n", "WIDTH = 20.0\n")
	first, expected, err := policy.compatibility(notebookV2Declaration, "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if expected["skill-work/part.py"] != digest([]byte("width = 20.0\n")) {
		t.Fatal("expected notebook digest does not follow the captured source")
	}
	wrapper := strings.Replace(notebookV2Declaration, "PARAMS = {}", "# a comment\nPARAMS = {}", 1)
	changed, _, err := policy.compatibility(wrapper, "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if changed != first {
		t.Fatal("a wrapper edit invalidated the v2 cache identity")
	}
	inputs["skill-work/dims.py"] = base64.StdEncoding.EncodeToString([]byte("WIDTH = 30.0\n"))
	module, _, err := policy.compatibility(notebookV2Declaration, "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if module != first {
		t.Fatal("a project input change invalidated the v2 cache identity")
	}
	inputs["skill-work/part.py"] = base64.StdEncoding.EncodeToString([]byte("width = 30.0\n"))
	notebook, expected, err := policy.compatibility(notebookV2Declaration, "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if notebook != first {
		t.Fatal("a notebook source edit invalidated the v2 cache identity")
	}
	if expected["skill-work/part.py"] != digest([]byte("width = 30.0\n")) {
		t.Fatal("expected notebook digest does not follow the edited source")
	}
}

// The v2 identity still binds the adapter, the sealed environment and the
// declared notebook paths, so a different adapter, environment or declaration
// never reuses a package.
func TestNotebookAdapterV2IdentityBindsAdapterEnvironmentAndPaths(t *testing.T) {
	policy, err := notebookDeclaration(notebookV2Declaration)
	if err != nil {
		t.Fatal(err)
	}
	inputs := notebookAdapterInputs("width = 20.0\n", "WIDTH = 20.0\n")
	first, _, err := policy.compatibility(notebookV2Declaration, "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	environment, _, err := policy.compatibility(notebookV2Declaration, "another seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if environment == first {
		t.Fatal("a sealed environment change did not invalidate the v2 cache identity")
	}
	moved := strings.Replace(notebookV2Declaration, "skill-work/part.py", "skill-work/other/part.py", 1)
	other, err := notebookDeclaration(moved)
	if err != nil {
		t.Fatal(err)
	}
	movedIdentity, _, err := other.compatibility(moved, "seal", map[string]string{
		"skill-work/other/part.py": inputs["skill-work/part.py"],
		"skill-work/dims.py":       inputs["skill-work/dims.py"],
	})
	if err != nil {
		t.Fatal(err)
	}
	if movedIdentity == first {
		t.Fatal("a declared path change did not invalidate the v2 cache identity")
	}
	// The v1 adapter keeps its conservative semantics and its own identity.
	v1, err := notebookDeclaration(notebookWrapper)
	if err != nil {
		t.Fatal(err)
	}
	v1Identity, _, err := v1.compatibility(notebookWrapper, "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if v1Identity == first {
		t.Fatal("the v1 and the v2 cache identities are interchangeable")
	}
	edited, _, err := v1.compatibility(strings.Replace(notebookWrapper, "PARAMS = {}", "# a comment\nPARAMS = {}", 1), "seal", inputs)
	if err != nil {
		t.Fatal(err)
	}
	if edited == v1Identity {
		t.Fatal("a wrapper edit did not invalidate the v1 cache identity")
	}
}

// Only the two documented adapters are accepted; an unknown one is refused
// instead of falling back to a default semantics.
func TestNotebookAdapterRejectsUnknownAdapter(t *testing.T) {
	for _, adapter := range []string{"simplecadapi-v3", "simplecadapi", "", "SIMPLECADAPI-V1"} {
		text := strings.Replace(notebookV2Declaration, "simplecadapi-v2", adapter, 1)
		if _, err := notebookDeclaration(text); err == nil {
			t.Fatal("unknown adapter accepted", adapter)
		}
	}
	for _, adapter := range []string{notebookAdapterV1, notebookAdapterV2} {
		text := strings.Replace(notebookV2Declaration, "simplecadapi-v2", adapter, 1)
		if _, err := notebookDeclaration(text); err != nil {
			t.Fatal("supported adapter refused", adapter, err)
		}
	}
}

// Uploaded cache state stays forbidden for every adapter: only a package the
// platform packed itself may be restored.
func TestNotebookAdapterRejectsUploadedCacheState(t *testing.T) {
	for _, wrapper := range []string{notebookWrapper, notebookV2Declaration} {
		policy, err := notebookDeclaration(wrapper)
		if err != nil {
			t.Fatal(err)
		}
		inputs := notebookAdapterInputs("width = 20.0\n", "WIDTH = 20.0\n")
		inputs["skill-work/__marimo__/uploaded.pkl"] = base64.StdEncoding.EncodeToString([]byte("untrusted"))
		if _, _, err := policy.compatibility(wrapper, "seal", inputs); err == nil {
			t.Fatal("uploaded cache state accepted", policy.Adapter)
		}
	}
}

// The build record names the adapter that governed the run and the cache
// package policy, which stays the same for every adapter.
func TestNotebookSummaryReportsActualAdapter(t *testing.T) {
	hash := strings.Repeat("a", 64)
	report := []byte(`{"version":1,"notebooks":[{"path":"skill-work/part.py","sha256":"` + hash + `","definition":"sha256:` + hash + `","cells":[{"key":"c1","status":"ran"}]}]}`)
	for _, adapter := range []string{notebookAdapterV1, notebookAdapterV2} {
		summary, err := notebookSummary(Product{NotebookReport: report, NotebookStatus: "restored", NotebookAdapter: adapter})
		if err != nil {
			t.Fatal(err)
		}
		if summary["adapter"] != adapter {
			t.Fatal("summary does not report the actual adapter", summary["adapter"])
		}
		if summary["policy"] != "simplecadapi-v1" {
			t.Fatal("the cache package policy changed", summary["policy"])
		}
	}
}
