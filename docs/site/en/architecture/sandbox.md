# Geometry sandbox

Production execution requires Linux bubblewrap and util-linux prlimit; missing isolation fails closed.
Go creates a disposable work directory and read-only input/runtime mounts, with no host network or business credentials.
Interpreter symlink chains retain the named runtime roots and the resolved base without mounting a shared parent directory.

Default execution limits are 60 seconds, 1 GiB address space, 256 processes, 256 MiB files/products and 1 MiB cumulative logs.
Timeout/log overflow kills the process group; publication rejects symlinks and nonregular output files.
Environment preparation counts toward the execution slot and timeout. IFC/DXF share three process-local slots; overload returns 429.

Set `SOURCEAEC_PYTHON` to an absolute external interpreter, or let Go prepare pinned Python 3.12 environments with uv-managed CPython.
IFC defaults to pinned IfcOpenShell/numpy; DXF to ezdxf. PEP 723 dependencies must use exact registry versions;
local paths, URLs, unpinned versions and command-line options are rejected. Installation occurs before isolated script execution.

The model program receives its output path as the first argument. Optional source maps go to `SOURCEAEC_MAP_OUT`;
Go binds their source digest. Project inputs are captured from PostgreSQL and mounted read-only at `SOURCEAEC_INPUTS_DIR`
(and `VIEWER_DATA_DIR`), limited to the project's allowed plans/skill-work files. Versions archive these inputs for replay.

Durable workflows seal venv/base runtime contents and recheck before/after execution. A venv linked to system `/usr` Python is insufficient;
use an isolated managed base. This is drift detection, not an OS snapshot or determinism guarantee.
See [configuration](/en/operations/configuration) and [workflows](/en/reference/workflows).

## Recovering execution scratch

Each attempt groups its work directory, input copy and optional notebook working cache under one private scratch root.
Go holds a file lock outside all geometry mounts. Completion, failure and cancellation remove that attempt immediately.

SIGKILL prevents Go cleanup, but the kernel releases its lock. Subsequent executions perform a bounded scan of the same
system temporary directory and reclaim roots older than one hour only when the current user, permissions and version
marker match and no holder retains the lock. Active attempts remain protected regardless of age. Symlinks, unrecognized
directories and legacy unmarked scratch are preserved.

Reclamation runs on subsequent execution; it is neither a background timer nor a disk quota. Idle hosts still need a system
temporary-directory retention policy. Persisted models, versions, published notebook caches and previews are outside this scope.
