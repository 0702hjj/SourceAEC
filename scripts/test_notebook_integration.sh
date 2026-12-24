#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail
: "${VIEWER_TEST_PG_DSN:?set a dedicated test database}"
: "${SOURCEAEC_TEST_NOTEBOOK_PYTHON:?provide an external managed SimpleCADAPI interpreter}"
export VIEWER_PG_DSN="$VIEWER_TEST_PG_DSN"
unset VIEWER_STORAGE_NAMESPACE
for executable in go bwrap prlimit; do
  command -v "$executable" >/dev/null || { echo "missing notebook integration prerequisite: $executable" >&2; exit 1; }
done
"$SOURCEAEC_TEST_NOTEBOOK_PYTHON" -I -B -c '
import importlib.metadata as metadata


def installed(name):
    try:
        return metadata.version(name)
    except metadata.PackageNotFoundError:
        return ""


sdk = installed("simplecadapi")
if sdk != "2.3.0.post1":
    raise SystemExit("simplecadapi 2.3.0.post1 is required by the notebook adapter, found: " + (sdk or "not installed"))
runtime = installed("marimo")
if not runtime.startswith("0.25."):
    raise SystemExit("marimo 0.25.x is required by the notebook adapter, found: " + (runtime or "not installed"))
'
repo_dir=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo_dir/server"
go test -count=1 ./internal/notebookcache ./internal/editing -run '^Test(Archive|Generation|Notebook)'
go test -race -count=5 ./internal/notebookcache ./internal/editing -run '^Test(Archive|Generation|NotebookPolicy|NotebookReport|NotebookAddressSpace|NotebookWorkflow)'
