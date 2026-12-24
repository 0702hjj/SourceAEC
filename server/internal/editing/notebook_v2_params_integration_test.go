// SPDX-License-Identifier: Apache-2.0
package editing

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

// notebookV2ParamsWrapper is the wrapper a frontend parameter edit targets. Its
// parameter dict holds the width the notebook reads, and it hands that value
// to the external SDK as a run_notebook override, so the parameter reaches the
// notebook without editing its source. The comment sits outside the PEP 723
// block, which has to stay valid TOML.
const notebookV2ParamsWrapper = `# /// script
# dependencies = []
# [tool.sourceaec.notebook]
# adapter = "simplecadapi-v2"
# notebooks = ["skill-work/part.py"]
# reuse = "declared"
# ///
# The design panel edits the width below; the wrapper passes it to the SDK as an override.
PARAMS = {"width": 20.0}
import os, sys, json, hashlib
from pathlib import Path
import ezdxf
from simplecadapi.runtime import run_notebook
source = Path(os.environ["SOURCEAEC_INPUTS_DIR"]) / "skill-work/part.py"
run = run_notebook(source, cache=True, overrides={"width": PARAMS["width"]})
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

// notebookV2ParamsRun executes the wrapper with the captured notebook and,
// when a previous attempt produced one, restores that attempt's private cache
// package.
func notebookV2ParamsRun(t *testing.T, s *Sandbox, model, wrapper string, previous Product) Product {
	t.Helper()
	ctx := context.WithValue(context.Background(), inputContextKey{}, map[string]string{
		"skill-work/part.py": base64.StdEncoding.EncodeToString([]byte(model)),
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

// The frontend parameter path under the v2 adapter: a designer changes a
// parameter in the design panel, the service rewrites the parameter literal of
// the wrapper and the wrapper hands the value to the external SDK as a
// run_notebook override. The v2 identity names the adapter, the environment
// and the declared paths, so the package is still restored; the SDK replaces
// the overridden cell (skipped), keeps the independent cell (cached) and runs
// again only the cells that read the width. The product is the one a full run
// with the same parameters produces.
func TestNotebookRealV2ParameterOverrideRecomputesOnlyAffectedCells(t *testing.T) {
	s := notebookSandbox(t)
	// The design panel reads the parameters of the wrapper statically, so the
	// frontend path needs a literal the service can rewrite.
	params, _, _, err := extractParams(notebookV2ParamsWrapper)
	if err != nil {
		t.Fatal(err)
	}
	if width, ok := params["width"].(float64); !ok || width != 20 {
		t.Fatal("the design panel cannot read the wrapper parameter", params)
	}
	// Cold: no cache package, every cell the override leaves alone runs.
	cold := notebookV2ParamsRun(t, s, notebookModel, notebookV2ParamsWrapper, Product{})
	if cold.NotebookStatus != "missing" {
		t.Fatal("unexpected notebook cache status", cold.NotebookStatus)
	}
	coldCells := notebookReportOf(t, cold).Notebooks[0].Cells
	if len(coldCells) != 5 {
		t.Fatal("unexpected notebook cell count", len(coldCells))
	}
	// Notebook order: the setup cell, the width cell, the height cell, the
	// body cell and the part cell.
	if coldCells[1].Status != "skipped" {
		t.Fatal("the overridden cell did not run as the SDK reports it", coldCells[1])
	}
	if cellStatus(coldCells, "cached") != 0 || cellStatus(coldCells, "ran") != 4 || cellStatus(coldCells, "skipped") != 1 {
		t.Fatal("the cold notebook did not run every cell the override leaves alone", coldCells)
	}
	// The same parameters run again: the package is restored and every cell
	// the override does not replace comes from the cache.
	hot := notebookV2ParamsRun(t, s, notebookModel, notebookV2ParamsWrapper, cold)
	if hot.NotebookStatus != "restored" {
		t.Fatal("unexpected notebook cache status", hot.NotebookStatus)
	}
	hotCells := notebookReportOf(t, hot).Notebooks[0].Cells
	if !reflect.DeepEqual(cellKeys(coldCells), cellKeys(hotCells)) {
		t.Fatal("cell identity changed between the cold and the hot run")
	}
	if hotCells[1].Status != "skipped" || hotCells[2].Status != "cached" || hotCells[3].Status != "cached" || hotCells[4].Status != "cached" {
		t.Fatal("the hot run did not restore the SDK cell cache", hotCells)
	}
	if cellStatus(hotCells, "cached") != 3 || cellStatus(hotCells, "ran") != 1 || cellStatus(hotCells, "skipped") != 1 {
		t.Fatal("unexpected hot cell counts", hotCells)
	}
	// The designer changes the width: the service rewrites the parameter
	// literal of the wrapper, the v2 identity does not change and the package
	// is restored.
	edited, err := replaceParams(notebookV2ParamsWrapper, map[string]any{"width": 30.0})
	if err != nil {
		t.Fatal(err)
	}
	changed := notebookV2ParamsRun(t, s, notebookModel, edited, hot)
	if changed.NotebookStatus != "restored" {
		t.Fatal("unexpected notebook cache status", changed.NotebookStatus)
	}
	changedCells := notebookReportOf(t, changed).Notebooks[0].Cells
	if !reflect.DeepEqual(cellKeys(coldCells), cellKeys(changedCells)) {
		t.Fatal("cell identity changed with the parameter")
	}
	// The width cell is skipped because the override replaces it, the
	// independent height cell stays cached and the cells reading the width
	// run again.
	if changedCells[1].Status != "skipped" {
		t.Fatal("the overridden cell did not stay skipped", changedCells[1])
	}
	if changedCells[2].Status != "cached" {
		t.Fatal("the independent cell was not restored", changedCells[2])
	}
	if changedCells[3].Status != "ran" || changedCells[4].Status != "ran" {
		t.Fatal("the cells reading the width did not run again", changedCells)
	}
	if cellStatus(changedCells, "cached") != 1 || cellStatus(changedCells, "ran") != 3 || cellStatus(changedCells, "skipped") != 1 {
		t.Fatal("the parameter change invalidated more than the affected cells", changedCells)
	}
	// A full run without a cache produces the same product, for the cold
	// parameters and for the changed ones.
	full := notebookV2ParamsRun(t, s, notebookModel, strings.Replace(edited, "cache=True", "cache=False", 1), Product{})
	coldFull := notebookV2ParamsRun(t, s, notebookModel, strings.Replace(notebookV2ParamsWrapper, "cache=True", "cache=False", 1), Product{})
	for _, pair := range [][2]Product{{cold, coldFull}, {changed, full}} {
		a, err := renderDXF(pair[0].Data)
		if err != nil {
			t.Fatal(err)
		}
		b, err := renderDXF(pair[1].Data)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatal("the restored cells changed geometry")
		}
	}
	if notebookReportOf(t, cold).Notebooks[0].Definition != notebookReportOf(t, coldFull).Notebooks[0].Definition {
		t.Fatal("the restored cell changed the SDK definition")
	}
	if notebookReportOf(t, changed).Notebooks[0].Definition != notebookReportOf(t, full).Notebooks[0].Definition {
		t.Fatal("the restored cell changed the SDK definition")
	}
	// The parameter reached the product: the two parameters are two models.
	coldGeometry, err := renderDXF(cold.Data)
	if err != nil {
		t.Fatal(err)
	}
	changedGeometry, err := renderDXF(changed.Data)
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(coldGeometry, changedGeometry) {
		t.Fatal("the parameter change did not reach the product")
	}
}
