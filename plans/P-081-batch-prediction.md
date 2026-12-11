# P-081 — Batch Prediction

- Milestone: M8
- Status: Done
- Dependencies: P-062
- Doc Ref: docs/15-prediction-service.md
- Started: 2026-07-10
- Finished: 2026-07-10

## Goal
Async batch prediction jobs untuk inferensi atas dataset besar.

## Scope
In:
- tabel `batch_prediction_jobs`
- upload input file (multipart) atau inline `inputs` sebagai sumber
- async worker
- tulis hasil ke storage
- status tracking
- download hasil
Out:
- streaming results
- SQL/connector sebagai sumber input (butuh P-085 Connectors)
- reuse satu file upload lintas beberapa job (butuh endpoint upload terpisah)

## Tasks
- [x] migration `batch_prediction_jobs`
- [x] service batch prediction
- [x] worker async
- [x] handlers API (submit, status, list, cancel, download)
- [x] tests unit + integration

## Acceptance Criteria
- [x] submit batch → diproses → results downloadable

## Notes
Hasil disimpan ke object storage; gunakan job queue yang sama dengan training worker jika memungkinkan.

## Design decisions

**Input source.** Either an inline `inputs` array (≤ 10 000 rows, JSON body) or a
`.csv` / `.jsonl` file uploaded as `multipart/form-data` on the same endpoint.
Inline rows are staged to storage as JSONL at submit, so the worker only ever
reads from one place. docs/15 shows an inline array; the plan asked for file
upload; both are served. "Query as source" is deferred — it needs the
Postgres/MySQL/S3 adapters of P-085, which are not built.

**Object keys are never caller-supplied (security).** The first cut of this slice
let the caller pass `input_key` directly, checking only its extension. That was a
cross-tenant read: the bucket is shared, the worker calls `store.Get(job.InputKey)`
on whatever key the job carries, and `resultRecord` echoes each row's source
columns into the downloadable result file. An authenticated caller in workspace A
could submit `{"input_key": "versions/<workspace-B>/v1/data.csv"}` and read out
another tenant's dataset version. The extension check bought nothing — every
dataset version on this platform is a `.csv`.

Closed by two changes that need each other:

* `validateInputKey` confines a key to `batch-predictions/{workspace_id}/uploads/`,
  and rejects anything not already in normalized relative form (`path.Clean(key) != key`),
  which is what stops `.../uploads/../../<other-ws>/uploads/x.csv` from passing the
  prefix test and then escaping it.
* `StageInput` is the only writer under that prefix. It generates the object name
  from a fresh UUID; the caller's filename picks the format and nothing else.

The HTTP layer refuses a JSON `input_key` outright (422, `details[].field = "input_key"`)
rather than ignoring it — a caller who believes they selected an object must not
silently get a job over a different input. `Submit` re-validates the key even
though the handler just generated it: `Submit` is a public entry point, and this
is the check that keeps tenants apart.

**Snapshot at submit.** `deployment_id`, `artifact_ref`, `input_schema` and
`output_schema` are copied onto the job row when it is accepted, read from the
same live route registry the real-time endpoint dispatches against. Resolving
them per chunk would let a redeploy or a contract edit mid-job split one result
file across two model versions.

**Frozen `reference_time`.** Set to the submit instant and passed to every
chunk. This is a deliberate departure from the real-time path, where
`reference_time` is the request time (P-088). A batch job spanning hours would
otherwise let `days_since(signup_date)` differ between its first and last row —
and a re-run of the same job would produce different features. Freezing makes a
job's output a pure function of its input. `predictor.predict_batch` takes
`reference_time` as a parameter for exactly this reason; only the real-time
`predict` defaults it to now.

**Chunked, vectorized scoring.** The worker sends 1 000 rows per call to a new
`POST /predict-batch` on the Python runtime, which loads the artifact once
(reusing the existing bundle cache) and calls `model.predict(X)` on the whole
chunk. Looping the single-row `/predict` would cost one HTTP round trip and one
one-row DataFrame per record.

**Row errors vs job errors.** A row that fails contract validation, or whose
derived features cannot be computed, gets an `error` cell in the result file and
does not reach the runtime; its chunk-mates are still scored. A runtime or
storage failure fails the job — it is not a property of any one row. A job whose
*every* row failed is reported `failed`, with the result file still written, so a
caller cannot download a file of nothing but errors and think it succeeded.

**Result file.** CSV: the source columns as read (so predictions can be joined
back to their inputs), then the prediction, `probabilities`, and `error`. The
prediction column is named after the capability's primary output field, suffixed
`_prediction` if that would collide with a source column. Column order comes
from the CSV header, or from the first record's keys (sorted) for JSONL.

**Cancellation.** Checked between chunks. A cancelled job stops without writing
a result file, and `Process` does not overwrite the `cancelled` status with a
terminal one the user did not ask for.

## Status Log
| Tanggal | Status | Catatan |
| --- | --- | --- |
| 2026-07-10 | Done | Migration `0022_batch_prediction_jobs` (deployment snapshot is deliberately not an FK — a result file must outlive a deleted deployment). Module lives in `prediction` (`batch_*.go`), not a new module: docs/15 owns batch, and it reuses the route registry, `coerceInputs` and the `Page` envelope. Queue subject `batch-predictions` is separate from training's `jobs` per docs/15 "Separate Real-Time and Batch Capacity". |
| 2026-07-10 | Done | Python: `predictor.predict_batch` + `POST /predict-batch`. Two alignment hazards found while writing it: (a) filtering `None` out of the results list would silently pair every prediction after a bad row with the wrong input record — the list is now index-aligned by construction; (b) the Go client rejects a response whose row count differs from the request's, for the same reason. |
| 2026-07-10 | Done | Tests: 16 service + 11 HTTP unit tests, 4 repository integration tests (verified against the compose Postgres, and `migrate down`/`up` round-trips cleanly), 10 Python `predict_batch` tests + 4 endpoint tests. `TestBatchProcess_CancelBetweenChunksStopsWithoutOutput` initially passed for the wrong reason — it tripped `Process`'s "not queued" early return and never entered the chunk loop; it now cancels from a post-chunk hook and asserts exactly one chunk was scored. |
| 2026-07-10 | Done | **Security fix before commit.** Review of the input path found a cross-tenant read: `resolveInput` accepted any caller-supplied `input_key` and only checked its extension, while the worker reads that key from the shared bucket and the result file echoes the input rows back. Fixed by confining keys to `batch-predictions/{workspace_id}/uploads/` (with a `path.Clean` normalization check that defeats `../` traversal out of the prefix), and adding a `multipart/form-data` upload branch on the submit endpoint that generates the key server-side. A JSON `input_key` is now rejected 422, not ignored. New env var `AIFORGE_BATCH_INPUT_MAX_MB` (default 1024) caps the upload via `http.MaxBytesReader` before any of it is buffered. Covered by `TestBatchSubmit_RejectsInputKeyOutsideWorkspacePrefix` (7 cases: other tenant's version, other workspace's uploads, `../` traversal, absolute, unnormalized, bare prefix, empty), `TestBatchStageInput_GeneratesKeyUnderWorkspacePrefix` (a `../../escape.csv` filename cannot escape), and 4 HTTP tests. |
| 2026-07-10 | Done | Not wired into the frontend — no batch prediction UI exists, and the FE track (P-100–109) is closed. `openapi/aiforge.yaml` carries the endpoints, so `pnpm api:gen` already types them for whoever builds that screen. |
