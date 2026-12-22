# Backend Guidelines

## Principles

- Keep metadata sources and file sources separate, and create one work identity
  per work rather than per source ([Core boundaries](../architecture/core-boundaries.md)).
- Prefer idempotent workflow steps.
- Preserve local and cached state when remote sources fail.
- Keep HTTP transport, domain transitions, persistence, and filesystem effects
  separable as features grow.
- Never drop the error of a workflow state write, a database write, or a JSON
  decode. An executor that carries on past a failed write logs it through
  `workflow.LogWriteError` or the helpers in
  `internal/httpapi/workflow_write_failures.go`. An optional JSON
  request body goes through `decodeOptionalJSONBody`, which answers 400 for a
  malformed body. A stored JSON read that tolerates an unreadable value says
  why in a comment and has an entry in `scripts/check-go-dropped-errors.go`.
- Register a new worker type in `workflowJobTypes`, with its executor and what
  its cancellation, its retry, and the end of its run do beyond the workflow
  tables. Its executor records its result through `workflow.Store.FinishJob`
  (`finishClaimedJob` in `internal/httpapi`), or through
  `workflow.FinishJobTx` in the transaction that writes its domain state, and
  starts nothing that follows from the result when it reports false. Add the
  result to `lateResults` in `job_late_result_test.go`, which fails for a worker
  type it does not cover
  ([Service Stop and Restart](../architecture/workflows/fetch-queue-and-review.md#service-stop-and-restart)).
- A panic in a goroutine outside a request ends the process, and the recover of
  a workflow job does not reach the goroutines that job starts. A new goroutine
  handles its own panic through `internal/panicguard`: work someone waits for
  returns an error, a loop runs through `Loop`, and a one-shot task on
  `Server.Go` releases what it holds in deferred calls.
- Move a domain out of `internal/httpapi` with all of its tables, then name
  them in `ownedTables` in `scripts/check-httpapi-sql.go`. A flag derived from
  other rows is written by one function, which every change to those rows
  calls in its transaction.
- Treat source-returned URLs and redirects as untrusted even when an
  administrator configured the source endpoint
  ([Outbound HTTP](security.md#outbound-http)), and sanitize user-facing source
  errors ([Errors, Logs, and Diagnostics](security.md#errors-logs-and-diagnostics)).
- Reuse a helper that already exists: the built-in `min` and `max`, the
  standard library, or a shared package such as `internal/sqlutil`. A copy that
  differs on purpose is named for the difference. `make duplicate-helper-check`
  reports an unexported function name that a second package defines, and a
  baseline entry that allows more copies than remain.
- Keep source files under 800 lines; a large file is not where new code goes
  ([file size ratchet](testing.md#continuous-integration)).

## Validation

Backend commands are in [Testing](testing.md#backend).

## Documentation

Update architecture docs for boundary or persistence changes. Update product
docs for user-visible behavior changes.
