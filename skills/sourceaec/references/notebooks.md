# Optional external notebook cache

Use only when a task explicitly relies on an installed SimpleCADAPI notebook runtime.
SourceAEC still accepts IFC or ASCII DXF products from user/agent-authored wrapper scripts.
It does not export every upstream format or preserve Python stacks/per-cell crash progress.
The verified contract is SimpleCADAPI `2.3.0.post1` with marimo `0.25.x` (pinned `0.25.2`);
marimo 0.26 breaks `run_notebook`.

Declare `tool.sourceaec.notebook` in PEP 723 metadata with adapter `simplecadapi-v1` or
`simplecadapi-v2`, up to 16 `skill-work/.../*.py` input paths and `reuse="declared"` only when reuse is safe.
The default `never` does not restore/persist state. Unobservable dynamic dependencies and
side effects require declared inputs or disabled reuse; do not infer determinism.

`simplecadapi-v1` keeps the conservative semantics: the wrapper source, the sealed environment and
every non-notebook input bind the cache package, so any change to them invalidates every cell.
`simplecadapi-v2` binds only the adapter, the sealed environment and the declared notebook paths:
a wrapper edit or a project-input change still restores the package, and SimpleCADAPI `2.3`'s
per-cell dependency digests decide which cells are invalidated. v2 needs SimpleCADAPI `2.3+` and
marimo `0.25.x`, and it expects the dependencies to be declared: local modules next to the notebook
and child notebooks run through `use` invalidate per cell, files listed in `[tool.simplecadapi] inputs`
are dependencies of every cell and conservatively invalidate all of them, and dynamic imports
(`importlib`, `__import__`) or undeclared files are not tracked at all. Environment contents, the
adapter and the declared paths still invalidate the whole package.

A frontend parameter edit reaches the notebook only when the wrapper hands the value to the SDK
as a `run_notebook` override: the overridden cell is `skipped`, the cells that read the value run
again and the rest stay `cached`. A wrapper that writes the change into the notebook source
instead gets the SDK's code and dependency digests as its invalidation rule, so keep the source
and the parameter consistent in the wrapper.

Read captured notebook inputs beneath `/inputs/`. Only server-owned, model/namespace-scoped
completed cache generations are restored into per-attempt writable `__marimo__` directories.
The sandbox keeps the runtime's cache signing key in the declared root, so the model-scoped
cache package carries that key and restored cells still verify; never disable signature
verification, and never place the key on a user input or shared host path.
Never upload pickle/cache state or use the SDK cell key as a stable SourceAEC business ID.

After the external SDK fully returns, emit version-1 completion JSON to
`SOURCEAEC_NOTEBOOK_REPORT`: each notebook has path, captured-source SHA-256,
SDK definition.content_hash (`sha256:<64 hex>`) and cells with key/status ran/cached/skipped.
Continue writing the normal IFC/DXF product to the first process argument.

`POST /api/v1/models/{id}/script/run`, `POST /api/v1/models/{id}/script/save` and
`POST /api/v1/models/{id}/script/rollback` return an optional
`notebook` field with the adapter, the cache status and the per-cell counts (`ran`/`cached`/`skipped`)
of that execution. It mirrors the `notebook` object of the build manifest and is absent for products
without notebooks, so agents can read the cache outcome from the raw tool response. A rollback replays
the version script, so its summary describes that rollback execution.

`GET /api/v1/models/{id}/notebooks` reads the notebook sources the current wrapper declares
(the staged wrapper wins) with path, sha256 and content; `PUT` on the same path writes a
declared notebook, or a local `.py` module of the declared skill-work root, back into the
shared project input and requires the current SHA-256 as `baseHash`. The project input is
shared with the other models of the project, so a write is visible to their next run too;
a notebook source change keeps the cache package identity, so only the affected cells are
invalidated.

The cache reuses cell-level results to reduce geometry work; it is not a general speed-up guarantee.
Restoring a package still costs deserialization, signature verification and package transfer, so
small or cheap cells can gain nothing and the total wall time may not shrink. Measure on real models
before relying on it.

Detailed limits and the complete report contract are in the platform documentation:
https://0702hjj.github.io/SourceAEC/en/architecture/notebooks
Upstream geometry APIs remain the responsibility of the installed SDK documentation.
