# Optional notebook cache

User-authored wrapper scripts can call external SimpleCADAPI notebooks and export IFC or ASCII DXF themselves.
This adapter adds no product format, bundled SDK, Python stack persistence or per-cell crash checkpoint.
The external SDK contract is verified with SimpleCADAPI `2.3.0.post1`; administrators install the geometry dependency.
That release requires marimo `0.25.x` (pinned to `0.25.2`): marimo 0.26 breaks `run_notebook`.

## Explicit declaration

Place this table in the wrapper's PEP 723 script comment block, prefixing every line with `#`:

```toml
[tool.sourceaec.notebook]
adapter = "simplecadapi-v1"  # or "simplecadapi-v2", see below
notebooks = ["skill-work/project/part.py"]
reuse = "declared"
```

Declare up to 16 project-input `.py` paths matching captured relative paths. Read them beneath `/inputs/` inside the sandbox.
The wrapper calls the SDK and writes the ordinary IFC/DXF output. `declared` explicitly asserts that reuse is safe for the author's
dependencies/side effects; the default or `never` does not restore/persist cache. Dynamic imports, clocks, random values and undeclared files
are not inferred deterministic. Use `never` or SDK `cache=False` where safety cannot be established.

## Adapter selection

`adapter` selects the compatibility semantics of the cache package. Two values exist:

| Adapter | Compatibility identity | Invalidation granularity |
| --- | --- | --- |
| `simplecadapi-v1` | Wrapper source + environment seal + all non-notebook inputs | Whole package: any change discards every cell |
| `simplecadapi-v2` | Adapter + environment seal + declared notebook paths | Per cell: the external SDK's per-cell dependency digests decide |

v1 keeps the conservative semantics: a wrapper edit or any non-notebook input change invalidates the whole package and every cell runs again.
v2 puts only the adapter, the environment seal and the declared notebook paths into the identity, so a wrapper edit or a project-input change
still restores the package and SimpleCADAPI `2.3`'s per-cell dependency digests decide which cells are invalidated: local modules next to the
notebook and child notebooks run through `use` invalidate per cell, and unaffected cells stay `cached`.

v2 requires SimpleCADAPI `2.3+` (with per-cell dependency digests) and marimo `0.25.x`, and it asks the author to declare dependencies:

- local modules and child notebooks are tracked by the SDK's static analysis, so an edit recomputes only the cells that read them;
- project files listed in `[tool.simplecadapi] inputs` are dependencies of every cell, so a change to them conservatively invalidates every cell
  rather than only the adjacent ones;
- dynamic imports (`importlib`, `__import__`) and undeclared files are not tracked by the SDK: their changes invalidate nothing and grant no
  determinism.

Environment contents, the adapter or the declared paths still invalidate the whole package: the adapter and the address-space budget are part of
the environment seal, and the declared paths decide where the SDK keeps its state and its cache signing key, so the key location stays stable.

Use `simplecadapi-v1`, or SDK `cache=False`, when the dependencies cannot be shown to be declared.

The frontend parameter form edits the parameter literal of the wrapper. The v2 per-cell reuse
holds only when the wrapper passes that value as `run_notebook(..., overrides=...)`: the
overridden cell is reported as `skipped`, only the cells that read the value run again and the
rest stay `cached`. If the wrapper writes the parameter into the notebook source instead,
invalidation follows the SDK's code and dependency digests (the edited cell and the cells below
it run again) and the override path takes no part in it, so the wrapper keeps the source and the
parameter consistent itself.

## Notebook source API

Clients can read and write the notebook sources a model declares, which is what editing
cells and local modules needs:

- `GET /api/v1/models/{id}/notebooks` returns the declared notebook sources with their
  metadata: `path`, `sha256`, byte count and `content`, plus the adapter, the reuse
  policy, where the declaration came from (`staging` or `script`), the project and the
  declared skill-work root. `include=modules` adds the local `.py` modules of that root.
- `PUT /api/v1/models/{id}/notebooks` accepts `{path, content, baseHash}` and writes the
  new content back into the shared project input. `baseHash` is the SHA-256 of the current
  content and a stale base returns 409; undeclared, out-of-root, missing and oversized
  requests fail with distinct errors; the content limit is 256 KiB.

The declaration comes from the staged wrapper first and from the current script otherwise,
so an uncommitted wrapper edit changes the declaration the API reports. A declared file
that the project inputs do not carry is an explicit error, not an empty file.

The path boundary is the shared project input: a writable path must be a declared notebook
or a local `.py` module of the declared skill-work root. That root is the common ancestor
directory of the declared notebooks and never rises above the model's own
`skill-work/<project>` root; the reserved `__marimo__` directories accept no writes.

The write lands in the shared project input, so the next execution reads the new content
and the other models of the same project read it too. This is not a model versioning
mechanism: saving a model and archiving its inputs keep their existing semantics. A
notebook source change does not alter the cache package identity, so the incremental
adapter invalidates only the affected cells and the rest stay `cached`.

## Isolation and data flow

```mermaid
flowchart LR
    PG[(Same-model PostgreSQL generation)] --> COPY[Verify digest / private cache copy]
    COPY --> SANDBOX[bubblewrap / fixed read-only inputs]
    SANDBOX --> SDK[User wrapper / external SDK]
    SDK --> REPORT[Completed report / product and environment checks]
    REPORT --> PACK[Bounded cache package / Go never decodes pickle]
    PACK --> COMMIT[Model publication or geometry checkpoint transaction]
    COMMIT --> PG
```

Only `__marimo__` beneath declared notebook parent directories becomes privately writable for each attempt.
Uploaded cache state at those reserved paths is rejected. Each attempt gets its own copy, so SDK cleanup cannot delete another attempt's data.
Cache restore is scoped to the database namespace/model; pickle is never shared between models.

The sandbox points `XDG_STATE_HOME` at the first declared root (`/inputs/<declared root>`), where the external runtime
keeps the key that signs its cache entries. That key is packed and restored with the model-scoped cache package, so a
fresh sandbox does not mint a new one and restored cells still verify. The key exists only inside the model cache
package, never on a user input or shared host path, and signature verification always stays enabled.

The v1 compatibility identity includes wrapper source, environment contents, administrator address-space budget, adapter policy and all non-notebook inputs.
Declared notebook code edits use the external SDK's code/value/dependency invalidation. SDK cell keys are not permanent business IDs.
Module/input changes conservatively invalidate the whole cache under v1. Environment/adapter upgrades do not reuse old packages.
The v2 identity holds only the adapter, the environment contents and the declared notebook paths, so a wrapper or project-input change still
restores the package and the SDK's per-cell dependency digests decide which cells are invalidated.

## Completion report

After the SDK returns completely, write JSON to `SOURCEAEC_NOTEBOOK_REPORT`:

```json
{
  "version": 1,
  "notebooks": [{
    "path": "skill-work/project/part.py",
    "sha256": "<64 lowercase hex SHA-256 of captured notebook bytes>",
    "definition": "sha256:<64 hex digest from SDK definition.content_hash>",
    "cells": [{"key": "<SDK cell key>", "status": "ran"}]
  }]
}
```

Every declared notebook needs a report. Statuses are `ran`, `cached` or `skipped`, limited to 10000 cells and a 1 MiB report.
Go checks source identities/report structure, product, source map and environment before accepting cache state.
`current.build.json` and version build records contain cache status, compatibility/generation identity, report digest,
cell counts and notebook definition identities. `notebook.adapter` names the adapter that governed the run and `notebook.policy`
is the cache package format policy, `simplecadapi-v1` for every adapter. `restored` means the package was restored; SDK `cached` counts show actual cell hits.
`missing`, `incompatible`, `corrupt`, `unavailable` and `disabled` explain cold execution.

`POST /api/v1/models/{id}/script/run`, `POST /api/v1/models/{id}/script/save` and
`POST /api/v1/models/{id}/script/rollback` add an optional
`notebook` field when the execution produced a notebook report. It mirrors the `notebook` object of
the build record: adapter, cache status, cell counts (`ran`/`cached`/`skipped`), the declared
notebook paths with their source and definition digests, and the report digest; the compatibility and
generation identities are included when the run produced a cache package. A rollback replays the
version script, so its summary describes that rollback execution instead of the previous run.
Products without notebooks omit the field.

Reports are validated execution output, not design compliance or certification of arbitrary side effects.
Missing/corrupt caches rerun required work rather than skip it.

## Cache cost and benefit

The cache reuses cell-level results to reduce geometry work; it is not a general speed-up
guarantee. Restoring a package still costs deserialization, signature verification and package
transfer, so small or cheap cells can gain nothing and the total wall time may not shrink — many
cache hits do not mean a faster run. The benefit depends on the real shape of a model, so measure
on real models before enabling it instead of extrapolating from synthetic samples.

## Lifecycle and resources

Packages are limited to 64 MiB, 4096 regular files and a 1 MiB manifest, with bounded traversal/paths, sizes and per-file hashes.
Go never unpickles data. Generations/references commit under the existing model lock/ownership fence;
obsolete unreferenced generations are collected after reference replacement. Execution materializes its private copy and releases SQL first.

Synchronous run/save accepts cache in the product transaction; durable execution accepts it with the geometry checkpoint.
Loss before checkpoint can repeat the whole unfinished script. Later product recovery retains the original workflow publication rules.
Model deletion removes cache state. One current generation per model is retained; there is no global cross-model disk/PG RSS quota.
Three build lifecycles remain shared. Include package bytes and SDK native memory in capacity planning.

The default address space remains 1 GiB. Administrators may set `SOURCEAEC_NOTEBOOK_AS_BYTES` (decimal bytes, 64 MiB–8 GiB),
only for explicitly declared notebook execution. Invalid settings fail closed. This is address space, not an RSS quota.
Changing the budget changes frozen environment identity and requires a new definition; clients cannot raise it in requests.
SDK dependencies may require a larger budget. Validate deployment using a dedicated database and `scripts/test_notebook_integration.sh`
with `SOURCEAEC_TEST_NOTEBOOK_PYTHON`; it checks the pinned published SDK (SimpleCADAPI `2.3.0.post1` and marimo `0.25.x`),
real cold/hot/partial equivalence, concurrency and recovery.
