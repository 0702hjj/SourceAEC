// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// notebookExecutor returns one fixed product, so run/save responses can be
// checked without an external geometry runtime.
type notebookExecutor struct {
	product Product
}

func (e notebookExecutor) Run(context.Context, string, string) (Product, error) {
	return e.product, nil
}

// notebookProductFixture builds a product that carries a completion report
// with the given cell statuses.
func notebookProductFixture(adapter, status string, cells ...string) Product {
	hash := strings.Repeat("a", 64)
	entries := make([]string, 0, len(cells))
	for i, cell := range cells {
		entries = append(entries, fmt.Sprintf(`{"key":"c%d","status":%q}`, i+1, cell))
	}
	report := fmt.Sprintf(`{"version":1,"notebooks":[{"path":"skill-work/part.py","sha256":%q,"definition":"sha256:%s","cells":[%s]}]}`,
		hash, hash, strings.Join(entries, ","))
	return Product{Data: fixtureIFC("notebook"), Environment: "fixture",
		NotebookReport: []byte(report), NotebookAdapter: adapter, NotebookStatus: status}
}

func notebookSummaryOf(t *testing.T, result map[string]any) map[string]any {
	t.Helper()
	summary, ok := result["notebook"].(map[string]any)
	if !ok {
		t.Fatal("result did not expose the notebook summary", result)
	}
	return summary
}

func TestScriptRunAndSaveExposeNotebookSummary(t *testing.T) {
	s, _ := testService(t, "ifc")
	s.Executor = notebookExecutor{product: notebookProductFixture("simplecadapi-v2", "restored", "ran", "cached", "skipped")}
	invoke(t, s, "PUT", "script", map[string]any{"script": "PARAMS = {'name':'notebook'}\n"})

	run := invoke(t, s, "POST", "script/run", nil).(map[string]any)
	summary := notebookSummaryOf(t, run)
	if summary["adapter"] != "simplecadapi-v2" || summary["status"] != "restored" {
		t.Fatal(summary)
	}
	if summary["policy"] != "simplecadapi-v1" {
		t.Fatal(summary)
	}
	cells, ok := summary["cells"].(map[string]int)
	if !ok || cells["ran"] != 1 || cells["cached"] != 1 || cells["skipped"] != 1 {
		t.Fatal(summary["cells"])
	}
	notebooks, ok := summary["notebooks"].([]map[string]string)
	if !ok || len(notebooks) != 1 || notebooks[0]["path"] != "skill-work/part.py" {
		t.Fatal(summary["notebooks"])
	}
	if hash, ok := summary["reportHash"].(string); !ok || hash == "" {
		t.Fatal(summary)
	}

	saved := invoke(t, s, "POST", "script/save", map[string]any{"note": "notebook"}).(map[string]any)
	if saved["version"] != "v1" {
		t.Fatal(saved)
	}
	saveSummary := notebookSummaryOf(t, saved)
	if saveSummary["adapter"] != "simplecadapi-v2" || saveSummary["status"] != "restored" {
		t.Fatal(saveSummary)
	}
	if saveCells, ok := saveSummary["cells"].(map[string]int); !ok || saveCells["cached"] != 1 {
		t.Fatal(saveSummary["cells"])
	}
}

func TestScriptRunWithoutNotebookReportOmitsSummary(t *testing.T) {
	s, _ := testService(t, "ifc")
	invoke(t, s, "PUT", "script", map[string]any{"script": "PARAMS = {'name':'plain'}\n"})
	run := invoke(t, s, "POST", "script/run", nil).(map[string]any)
	if _, present := run["notebook"]; present {
		t.Fatal("plain product exposed a notebook summary", run)
	}
	saved := invoke(t, s, "POST", "script/save", nil).(map[string]any)
	if _, present := saved["notebook"]; present {
		t.Fatal("plain product exposed a notebook summary", saved)
	}
}

// A rollback replays the version script, so it reports the cache state of that
// replay instead of leaving the previous run's summary in place.
func TestScriptRollbackExposesNotebookSummary(t *testing.T) {
	s, _ := testService(t, "ifc")
	s.Executor = notebookExecutor{product: notebookProductFixture("simplecadapi-v2", "restored", "ran", "cached")}
	invoke(t, s, "PUT", "script", map[string]any{"script": "PARAMS = {'name':'notebook'}\n"})
	invoke(t, s, "POST", "script/save", map[string]any{"note": "notebook"})

	rolled := invoke(t, s, "POST", "script/rollback", map[string]any{"version": "v1"}).(map[string]any)
	if rolled["version"] != "v1" {
		t.Fatal(rolled)
	}
	summary := notebookSummaryOf(t, rolled)
	if summary["adapter"] != "simplecadapi-v2" || summary["status"] != "restored" {
		t.Fatal(summary)
	}
	if cells, ok := summary["cells"].(map[string]int); !ok || cells["cached"] != 1 || cells["ran"] != 1 {
		t.Fatal(summary["cells"])
	}
}

func TestScriptRollbackWithoutNotebookReportOmitsSummary(t *testing.T) {
	s, _ := testService(t, "ifc")
	invoke(t, s, "PUT", "script", map[string]any{"script": "PARAMS = {'name':'plain'}\n"})
	invoke(t, s, "POST", "script/save", nil)

	rolled := invoke(t, s, "POST", "script/rollback", map[string]any{"version": "v1"}).(map[string]any)
	if _, present := rolled["notebook"]; present {
		t.Fatal("plain product exposed a notebook summary", rolled)
	}
}
