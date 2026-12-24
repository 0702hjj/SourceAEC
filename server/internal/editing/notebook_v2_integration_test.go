// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

// Synthetic user geometry for the incremental adapter: a notebook that reads a
// local module next to it, plus one cell that depends on nothing but its own
// code. The cells are reported in notebook order: the setup cell, the cell
// reading the module, the independent cell, the cell building the solid and
// the cell wrapping it in a part.
const notebookV2Model = `# /// script
# [tool.simplecadapi]
# id = "part"
# ///
import marimo
app = marimo.App()
with app.setup:
    import simplecadapi as scad
@app.cell
def _():
    from dims import WIDTH
    width = WIDTH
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
const notebookV2Wrapper = `# /// script
# dependencies = []
# [tool.sourceaec.notebook]
# adapter = "simplecadapi-v2"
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

// notebookV2Run executes the wrapper with the captured notebook and module
// and, when a previous attempt produced one, restores that attempt's private
// cache package.
func notebookV2Run(t *testing.T, s *Sandbox, model, module, wrapper string, previous Product) Product {
	t.Helper()
	ctx := context.WithValue(context.Background(), inputContextKey{}, map[string]string{
		"skill-work/part.py": base64.StdEncoding.EncodeToString([]byte(model)),
		"skill-work/dims.py": base64.StdEncoding.EncodeToString([]byte(module)),
	})
	if previous.NotebookCache != nil {
		ctx = context.WithValue(ctx, notebookContextKey{}, *previous.NotebookCache)
	}
	product, err := s.Run(ctx, wrapper, "dxf")
	if err != nil {
		t.Fatal(err)
	}
	if err = validateProduct(product.Data, "dxf"); err != nil {
		t.Fatal(err)
	}
	return product
}

// The incremental adapter keeps a package across a wrapper edit, a project
// input change and a notebook source change, and lets the external SDK decide
// which cells survive: the cell reading the edited module runs again, the
// independent cell stays cached and the product is the one a full run without
// a cache produces.
func TestNotebookRealV2ModuleAndWrapperChangesStayIncremental(t *testing.T) {
	s := notebookSandbox(t)
	cold := notebookV2Run(t, s, notebookV2Model, "WIDTH = 20.0\n", notebookV2Wrapper, Product{})
	if cold.NotebookCache == nil {
		t.Fatal("cold notebook produced no cache package")
	}
	if cold.NotebookStatus != "missing" {
		t.Fatal("unexpected notebook cache status", cold.NotebookStatus)
	}
	coldCells := notebookReportOf(t, cold).Notebooks[0].Cells
	if len(coldCells) != 5 {
		t.Fatal("unexpected notebook cell count", len(coldCells))
	}
	if cellStatus(coldCells, "cached") != 0 || cellStatus(coldCells, "ran") != len(coldCells) {
		t.Fatal("cold notebook did not run every cell")
	}
	hot := notebookV2Run(t, s, notebookV2Model, "WIDTH = 20.0\n", notebookV2Wrapper, cold)
	if hot.NotebookStatus != "restored" {
		t.Fatal("unexpected notebook cache status", hot.NotebookStatus)
	}
	hotCells := notebookReportOf(t, hot).Notebooks[0].Cells
	if cellStatus(hotCells, "cached") != len(hotCells)-1 || cellStatus(hotCells, "ran") != 1 {
		t.Fatal("hot notebook did not restore the SDK cell cache")
	}
	if !reflect.DeepEqual(cellKeys(coldCells), cellKeys(hotCells)) {
		t.Fatal("cell identity changed between the cold and the hot run")
	}
	// The module changed: the package is still restored, the cell reading the
	// module runs again and the independent cell stays cached.
	changed := notebookV2Run(t, s, notebookV2Model, "WIDTH = 30.0\n", notebookV2Wrapper, hot)
	if changed.NotebookStatus != "restored" {
		t.Fatal("unexpected notebook cache status", changed.NotebookStatus)
	}
	changedCells := notebookReportOf(t, changed).Notebooks[0].Cells
	if len(changedCells) != len(coldCells) {
		t.Fatal("the notebook changed its cell count")
	}
	if !reflect.DeepEqual(cellKeys(coldCells), cellKeys(changedCells)) {
		t.Fatal("cell identity changed with the module")
	}
	if changedCells[1].Status != "ran" {
		t.Fatal("the cell reading the edited module did not run again", changedCells[1])
	}
	if changedCells[2].Status != "cached" {
		t.Fatal("the independent cell was not restored", changedCells[2])
	}
	if cellStatus(changedCells, "cached") != 1 {
		t.Fatal("the module change did not invalidate exactly the dependent cells", changedCells)
	}
	// The wrapper changed: the package is still restored and every cell that
	// does not read the module stays cached.
	edited := strings.Replace(notebookV2Wrapper, "PARAMS = {}", "# a comment that changes the wrapper\nPARAMS = {}", 1)
	wrapperChanged := notebookV2Run(t, s, notebookV2Model, "WIDTH = 30.0\n", edited, changed)
	if wrapperChanged.NotebookStatus != "restored" {
		t.Fatal("unexpected notebook cache status", wrapperChanged.NotebookStatus)
	}
	wrapperCells := notebookReportOf(t, wrapperChanged).Notebooks[0].Cells
	if cellStatus(wrapperCells, "cached") != len(wrapperCells)-1 || cellStatus(wrapperCells, "ran") != 1 {
		t.Fatal("the wrapper change invalidated the cached cells", wrapperCells)
	}
	if !reflect.DeepEqual(cellKeys(coldCells), cellKeys(wrapperCells)) {
		t.Fatal("cell identity changed with the wrapper")
	}
	// The notebook source changed: the package is still restored, the edited
	// cell runs again, the cell it does not touch stays cached and the report
	// still describes the source this run used.
	editedModel := strings.Replace(notebookV2Model, "height = 3.0", "height = 4.0", 1)
	sourceChanged := notebookV2Run(t, s, editedModel, "WIDTH = 30.0\n", notebookV2Wrapper, wrapperChanged)
	if sourceChanged.NotebookStatus != "restored" {
		t.Fatal("unexpected notebook cache status", sourceChanged.NotebookStatus)
	}
	sourceCells := notebookReportOf(t, sourceChanged).Notebooks[0].Cells
	if len(sourceCells) != len(coldCells) {
		t.Fatal("the notebook changed its cell count")
	}
	if sourceCells[1].Status != "cached" {
		t.Fatal("the untouched cell did not stay cached", sourceCells[1])
	}
	if sourceCells[2].Status != "ran" {
		t.Fatal("the edited cell did not run again", sourceCells[2])
	}
	if cellStatus(sourceCells, "cached") != 1 {
		t.Fatal("the source edit invalidated more than the edited cells", sourceCells)
	}
	// A full run without a cache produces the same product.
	full := notebookV2Run(t, s, notebookV2Model, "WIDTH = 30.0\n", strings.Replace(notebookV2Wrapper, "cache=True", "cache=False", 1), Product{})
	editedFull := notebookV2Run(t, s, editedModel, "WIDTH = 30.0\n", strings.Replace(notebookV2Wrapper, "cache=True", "cache=False", 1), Product{})
	for _, pair := range [][2]Product{{cold, hot}, {changed, full}, {wrapperChanged, full}, {sourceChanged, editedFull}} {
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
	fullReport := notebookReportOf(t, full)
	if notebookReportOf(t, changed).Notebooks[0].Definition != fullReport.Notebooks[0].Definition {
		t.Fatal("the restored cell changed the SDK definition")
	}
	if notebookReportOf(t, sourceChanged).Notebooks[0].Definition != notebookReportOf(t, editedFull).Notebooks[0].Definition {
		t.Fatal("the restored cell changed the SDK definition")
	}
}
