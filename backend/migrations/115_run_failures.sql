-- Why a workflow run failed or finished partial, and which runs repeat one
-- task.
--
-- failure_code is the stable code FinishJobTx records from the type of the
-- error that stopped the run. Empty means unknown, as for every run that ended
-- before this column existed.
--
-- task_key is equal for two runs of one workflow that were asked to do the
-- same thing: it is the run's input without who asked, why and when it was
-- queued, and choices that do not change the target, such as how deep the
-- library setting has a scan look. It is NULL when the input does not say what
-- the run was for, which keeps the run a task of its own: a run without
-- recorded input, and a ranking pull that had not taken its lists.
-- A subscription refresh always covers every subscription, and a Record media
-- details run every file without them, so their empty input is complete. A backup always copies the whole database, so a scheduled and a
-- manual one are the same task.
ALTER TABLE workflow_run ADD COLUMN failure_code TEXT NOT NULL DEFAULT '';
ALTER TABLE workflow_run ADD COLUMN task_key TEXT GENERATED ALWAYS AS (
  CASE WHEN NOT json_valid(input_json) THEN NULL
    WHEN workflow_code = 'database_backup' THEN workflow_code || ' {}'
    WHEN input_json = '{}' AND workflow_code NOT IN ('creator_subscription_refresh', 'record_media_probe') THEN NULL
    WHEN workflow_code IN ('dlsite_popular_collection', 'remote_popular_collection')
      AND COALESCE(json_type(input_json, '$.list_ids'), '') <> 'array' THEN NULL
    ELSE workflow_code || ' ' || json_remove(input_json,
      '$.requested_by_user_id', '$.requestedByUserId', '$.actorUserId',
      '$.joined_trigger_ids', '$.trigger_reason', '$.reason',
      '$.full_fallback_reason', '$.directory_event_at', '$.observed_directories',
      '$.request_id', '$.forgetNodeId', '$.keep_location_id', '$.target_count', '$.scan_depth',
      '$.decisions', '$.min_free_bytes', '$.provider_id', '$.model',
      '$.remoteMetadataFallback', '$.purchaseBonusAutoLink', '$.availability_watch') END
) VIRTUAL;

-- The runs of one task by the order they ended. The key is indexed by its
-- start, because the input of a run over many files is long; a query compares
-- the whole of a longer key too. The status is there so that counting a task's
-- failures reads the index only.
CREATE INDEX idx_workflow_run_task ON workflow_run(substr(task_key, 1, 160), finished_at, id, status)
  WHERE task_key IS NOT NULL AND finished_at IS NOT NULL AND status IN ('succeeded', 'partial', 'failed');
