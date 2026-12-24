// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"encoding/json"

	"ifcviewer/server/internal/notebookcache"
)

// The adapter names accepted in tool.sourceaec.notebook.adapter. An adapter
// selects the compatibility semantics of a cache package, not its format:
// the package format and its manifest policy string stay notebookcache.Policy
// for every adapter. notebookAdapterV1 and notebookcache.Policy spell the same
// word, but only the first one names a compatibility behaviour.
const (
	notebookAdapterV1 = "simplecadapi-v1"
	notebookAdapterV2 = "simplecadapi-v2"
)

// notebookAdapterAccepted reports whether a declaration names a supported
// adapter. An unknown adapter is refused; it never falls back to a
// conservative default, because the caller would not know which semantics
// the cache package carries.
func notebookAdapterAccepted(adapter string) bool {
	return adapter == notebookAdapterV1 || adapter == notebookAdapterV2
}

// v1Identity keeps the conservative semantics unchanged: the wrapper source,
// the sealed environment and every non-notebook input bind the package, so a
// change to any of them discards the whole cache.
func v1Identity(script, environment string, notebooks []string, other map[string]string) (string, error) {
	raw, err := json.Marshal(struct {
		Policy, Script, Environment string
		Paths                       []string
		Inputs                      map[string]string
	}{notebookcache.Policy, digest([]byte(script)), environment, notebooks, other})
	if err != nil {
		return "", err
	}
	return digest(raw), nil
}

// v2Identity binds the adapter, the sealed environment and the declared
// notebook paths only. The wrapper source and the other project inputs stay
// out of it, so a wrapper edit or a project-input change still restores the
// package and the external SDK's per-cell dependency digests decide which
// cells survive it. The declared paths stay in the identity because they
// decide where the runtime keeps its state and its cache signing key.
func v2Identity(adapter, environment string, notebooks, roots []string) (string, error) {
	raw, err := json.Marshal(struct {
		Adapter, Environment string
		Paths                []string
		Roots                []string
	}{adapter, environment, notebooks, roots})
	if err != nil {
		return "", err
	}
	return digest(raw), nil
}
