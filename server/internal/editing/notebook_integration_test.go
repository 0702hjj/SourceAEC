// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Synthetic user geometry, not a maintained platform runtime or SDK shim.
const notebookModel = `# /// script
# [tool.simplecadapi]
# id = "part"
# ///
import marimo
app = marimo.App()
with app.setup:
    import simplecadapi as scad
@app.cell
def _():
    width = 20.0
    return (width,)
@app.cell
def _():
    height = 3.0
    return (height,)
@app.cell
def _(width, height):
    body = scad.make_box_rsolid(width, height, 2.0)
    return (body,)
@app.cell
def _(body):
    part = scad.Part(part_id="part", body=body)
    return (part,)
if __name__ == "__main__":
    app.run()
`
const notebookWrapper = `# /// script
# dependencies = []
# [tool.sourceaec.notebook]
# adapter = "simplecadapi-v1"
# notebooks = ["skill-work/part.py"]
# reuse = "declared"
# ///
PARAMS = {}
import os, sys, json, hashlib
from pathlib import Path
import ezdxf
from simplecadapi.runtime import run_notebook
source = Path(os.environ["SOURCEAEC_INPUTS_DIR"]) / "skill-work/part.py"
run = run_notebook(source, cache=True)
doc = ezdxf.new()
lines = []
for edge in run.product.body.edges():
    start = edge.get_start_vertex().get_coordinates()
    end = edge.get_end_vertex().get_coordinates()
    lines.append(((start[0], start[1]), (end[0], end[1])))
for start, end in sorted(lines):
    doc.modelspace().add_line(start, end)
doc.modelspace().add_text("volume=" + format(run.product.body.get_volume(), ".12g"))
doc.saveas(sys.argv[1])
report = {"version": 1, "notebooks": [{"path": "skill-work/part.py", "sha256": hashlib.sha256(source.read_bytes()).hexdigest(), "definition": run.definition.content_hash, "cells": [{"key": c.key, "status": c.status} for c in run.cells]}]}
Path(os.environ["SOURCEAEC_NOTEBOOK_REPORT"]).write_text(json.dumps(report))
`

func notebookSandbox(t *testing.T) *Sandbox {
	t.Helper()
	python := os.Getenv("SOURCEAEC_TEST_NOTEBOOK_PYTHON")
	if python == "" {
		t.Skip("SOURCEAEC_TEST_NOTEBOOK_PYTHON with external SimpleCADAPI required")
	}
	s := NewSandbox()
	s.Python = python
	s.NotebookAddressSpace = 2 << 30
	return s
}
func notebookReportOf(t *testing.T, p Product) notebookReport {
	t.Helper()
	var result notebookReport
	if err := json.Unmarshal(p.NotebookReport, &result); err != nil {
		t.Fatal(err)
	}
	return result
}
func cachedCells(report notebookReport) int {
	n := 0
	for _, r := range report.Notebooks {
		for _, c := range r.Cells {
			if c.Status == "cached" {
				n++
			}
		}
	}
	return n
}

// notebookRun executes the wrapper with the captured notebook source and, when a
// previous attempt produced one, restores that attempt's private cache package.
func notebookRun(t *testing.T, s *Sandbox, source, wrapper string, previous Product) Product {
	t.Helper()
	ctx := context.WithValue(context.Background(), inputContextKey{}, map[string]string{"skill-work/part.py": base64.StdEncoding.EncodeToString([]byte(source))})
	if previous.NotebookCache != nil {
		ctx = context.WithValue(ctx, notebookContextKey{}, *previous.NotebookCache)
	}
	result, err := s.Run(ctx, wrapper, "dxf")
	if err != nil {
		t.Fatal(err)
	}
	if err = validateProduct(result.Data, "dxf"); err != nil {
		t.Fatal(err)
	}
	return result
}

// The cell-level incremental cache contract of the external SDK adapter: an
// unmodified independent cell is restored from the restored cache package, the
// edited cell runs again, and the product is the one a full run without the
// cache produces. SourceAEC reports the SDK's own per-cell outcome and never
// decides which cell may be reused.
func TestNotebookRealColdHotAndPartialEquivalent(t *testing.T) {
	s := notebookSandbox(t)
	cold := notebookRun(t, s, notebookModel, notebookWrapper, Product{})
	if cold.NotebookCache == nil {
		t.Fatal("cold notebook produced no cache package")
	}
	if cold.NotebookStatus != "missing" {
		t.Fatal("unexpected notebook cache status", cold.NotebookStatus)
	}
	hot := notebookRun(t, s, notebookModel, notebookWrapper, cold)
	if hot.NotebookStatus != "restored" {
		t.Fatal("unexpected notebook cache status", hot.NotebookStatus)
	}
	changed := strings.Replace(notebookModel, "width = 20.0", "width = 30.0", 1)
	partial := notebookRun(t, s, changed, notebookWrapper, hot)
	if partial.NotebookStatus != "restored" {
		t.Fatal("unexpected notebook cache status", partial.NotebookStatus)
	}
	full := notebookRun(t, s, changed, strings.Replace(notebookWrapper, "cache=True", "cache=False", 1), Product{})
	coldReport, hotReport := notebookReportOf(t, cold), notebookReportOf(t, hot)
	partialReport, fullReport := notebookReportOf(t, partial), notebookReportOf(t, full)
	for _, report := range []notebookReport{coldReport, hotReport, partialReport, fullReport} {
		if report.Version != 1 || len(report.Notebooks) != 1 || report.Notebooks[0].Path != "skill-work/part.py" {
			t.Fatal("unexpected notebook completion report structure")
		}
		if !notebookHash.MatchString(report.Notebooks[0].Definition) {
			t.Fatal("SDK definition is not a sha256 identity")
		}
		if len(report.Notebooks[0].Cells) == 0 {
			t.Fatal("SDK reported no cell")
		}
	}
	coldCells, hotCells := coldReport.Notebooks[0].Cells, hotReport.Notebooks[0].Cells
	partialCells := partialReport.Notebooks[0].Cells
	// Cold: every cell ran, none of them came from the cache.
	if cellStatus(coldCells, "cached") != 0 || cellStatus(coldCells, "ran") != len(coldCells) {
		t.Fatal("cold notebook did not run every cell")
	}
	// Hot: the SDK restored every cell of the notebook but the setup cell,
	// which the runtime never caches.
	if cellStatus(hotCells, "cached") != len(hotCells)-1 || cellStatus(hotCells, "ran") != 1 {
		t.Fatal("hot notebook did not restore the SDK cell cache")
	}
	// The notebook keeps its cell identities while its code is unchanged.
	if !reflect.DeepEqual(cellKeys(coldCells), cellKeys(hotCells)) {
		t.Fatal("cell identity changed between the cold and the hot run")
	}
	// Partial: the edit invalidated the edited cell and the cells reading it,
	// while the independent cell was restored from the cache package.
	restored := cellKeysWithStatus(partialCells, "cached")
	if len(restored) != 1 {
		t.Fatal("the independent cell was not restored alone", restored)
	}
	if !containsKey(cellKeys(coldCells), restored[0]) {
		t.Fatal("the restored cell is not a cell of the notebook", restored[0])
	}
	if cellStatus(partialCells, "ran") == 0 || len(partialCells) != len(coldCells) {
		t.Fatal("the edited cell did not run again")
	}
	// The restored cell kept its identity, so the cache returned the value of
	// the cell the edit did not touch, and the run is the one without a cache.
	for _, pair := range [][2]Product{{cold, hot}, {partial, full}} {
		a, err := renderDXF(pair[0].Data)
		if err != nil {
			t.Fatal(err)
		}
		b, err := renderDXF(pair[1].Data)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatal("cache changed geometry")
		}
	}
	if hotReport.Notebooks[0].Definition != coldReport.Notebooks[0].Definition {
		t.Fatal("the restored cell changed the SDK definition")
	}
	if partialReport.Notebooks[0].Definition != fullReport.Notebooks[0].Definition {
		t.Fatal("the restored cell changed the SDK definition")
	}
}

func cellStatus(cells []notebookCell, status string) int {
	n := 0
	for _, cell := range cells {
		if cell.Status == status {
			n++
		}
	}
	return n
}
func cellKeys(cells []notebookCell) []string {
	keys := make([]string, 0, len(cells))
	for _, cell := range cells {
		keys = append(keys, cell.Key)
	}
	return keys
}
func cellKeysWithStatus(cells []notebookCell, status string) []string {
	keys := []string{}
	for _, cell := range cells {
		if cell.Status == status {
			keys = append(keys, cell.Key)
		}
	}
	return keys
}
func containsKey(keys []string, key string) bool {
	for _, candidate := range keys {
		if candidate == key {
			return true
		}
	}
	return false
}

func TestNotebookRealConcurrentPrivateCopies(t *testing.T) {
	s := notebookSandbox(t)
	ctx := context.WithValue(context.Background(), inputContextKey{}, map[string]string{"skill-work/part.py": base64.StdEncoding.EncodeToString([]byte(notebookModel))})
	cold, err := s.Run(ctx, notebookWrapper, "dxf")
	if err != nil {
		t.Fatal(err)
	}
	ctx = context.WithValue(ctx, notebookContextKey{}, *cold.NotebookCache)
	type result struct {
		product Product
		err     error
	}
	done := make(chan result, 2)
	for range 2 {
		go func() { p, err := s.Run(ctx, notebookWrapper, "dxf"); done <- result{p, err} }()
	}
	for range 2 {
		select {
		case got := <-done:
			if got.err != nil {
				t.Fatal(got.err)
			}
			if cachedCells(notebookReportOf(t, got.product)) == 0 {
				t.Fatal("concurrent SDK cache was cleared by another attempt")
			}
			if notebookReportOf(t, got.product).Notebooks[0].Definition != notebookReportOf(t, cold).Notebooks[0].Definition {
				t.Fatal("concurrent cache changed definition")
			}
		case <-time.After(90 * time.Second):
			t.Fatal("concurrent notebook execution did not finish")
		}
	}
}

func TestNotebookRealFrozenBudgetAndAdapter(t *testing.T) {
	s := notebookSandbox(t)
	ctx := context.WithValue(context.Background(), inputContextKey{}, map[string]string{"skill-work/part.py": base64.StdEncoding.EncodeToString([]byte(notebookModel))})
	seal, err := s.Freeze(ctx, notebookWrapper, "dxf")
	if err != nil {
		t.Fatal(err)
	}
	product, err := s.RunFrozen(ctx, notebookWrapper, "dxf", seal)
	if err != nil || product.Environment != seal.Digest {
		t.Fatal("frozen notebook environment mismatch", err)
	}
	s.NotebookAddressSpace = 3 << 30
	if _, err = s.RunFrozen(ctx, notebookWrapper, "dxf", seal); err == nil {
		t.Fatal("changed administrator budget reused old frozen definition")
	}
	engine, err := executionEngine(notebookWrapper)
	if err != nil || engine != notebookWorkflowEngine {
		t.Fatal(engine, err)
	}
	if engine, err = executionEngine("PARAMS = {}\n"); err != nil || engine != workflowEngine {
		t.Fatal("legacy whole-script adapter changed", engine, err)
	}
}

func TestNotebookRealModuleAndDeclaredInputInvalidation(t *testing.T) {
	s := notebookSandbox(t)
	for _, kind := range []string{"module", "input"} {
		t.Run(kind, func(t *testing.T) {
			model := notebookModel
			key, old, newValue := "skill-work/dims.py", "WIDTH = 20.0\n", "WIDTH = 30.0\n"
			code := "from dims import WIDTH\n    width = WIDTH"
			if kind == "input" {
				key, old, newValue = "skill-work/data.json", `{"width":20.0}`, `{"width":30.0}`
				code = "import json\n    from pathlib import Path\n    width = json.loads(Path('/inputs/skill-work/data.json').read_text())['width']"
			}
			model = strings.Replace(model, "width = 20.0", code, 1)
			run := func(value, wrapper string, previous Product) Product {
				t.Helper()
				ctx := context.WithValue(context.Background(), inputContextKey{}, map[string]string{"skill-work/part.py": base64.StdEncoding.EncodeToString([]byte(model)), key: base64.StdEncoding.EncodeToString([]byte(value))})
				if previous.NotebookCache != nil {
					ctx = context.WithValue(ctx, notebookContextKey{}, *previous.NotebookCache)
				}
				product, err := s.Run(ctx, wrapper, "dxf")
				if err != nil {
					t.Fatal(err)
				}
				return product
			}
			initial := run(old, notebookWrapper, Product{})
			changed := run(newValue, notebookWrapper, initial)
			if changed.NotebookStatus != "incompatible" || cachedCells(notebookReportOf(t, changed)) != 0 {
				t.Fatal("dependency change reused old cells", changed.NotebookStatus)
			}
			full := run(newValue, strings.Replace(notebookWrapper, "cache=True", "cache=False", 1), Product{})
			a, err := renderDXF(changed.Data)
			if err != nil {
				t.Fatal(err)
			}
			b, err := renderDXF(full.Data)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(a, b) || notebookReportOf(t, changed).Notebooks[0].Definition != notebookReportOf(t, full).Notebooks[0].Definition {
				t.Fatal("dependency invalidation differs from full execution")
			}
		})
	}
}
