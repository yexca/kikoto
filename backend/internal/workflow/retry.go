package workflow

// ResumableWorkerTypesSQL lists the worker types whose failed job a retry
// queues again on the same run, as a SQL list.
const ResumableWorkerTypesSQL = `(
	'remote_work_fetch', 'remote_media_cache', 'media_cache_limit_cleanup', 'media_cache_cleanup',
	'local_media_delete', 'local_location_cleanup', 'media_location_cleanup', 'work_folder_edit',
	'metadata_family_sync', 'metadata_genre_names', 'custom_workflow', 'llm_translation', 'asr_transcription'
)`

// retryableRunSQL reports that a retry can do the run's work again: by a new
// run of the workflows that repeat their input, or by resuming the failed job
// of the others. A Fetch that waits for an address review failed its job and
// resumes too. A translation or transcription is retried where its items and
// results are reviewed, not from its run.
const retryableRunSQL = `CASE WHEN run.status = 'failed' AND run.workflow_code IN
			('local_library_scan', 'local_media_index', 'record_media_probe', 'source_presence_check', 'metadata_sync', 'database_backup') THEN 1
		WHEN run.status = 'failed' OR (run.status = 'partial' AND run.workflow_code = 'remote_work_fetch') THEN EXISTS (
			SELECT 1 FROM workflow_job AS failed WHERE failed.workflow_run_id = run.id AND failed.status = 'failed' AND failed.recoverable = 1
				AND failed.worker_type NOT IN ('llm_translation', 'asr_transcription') AND failed.worker_type IN ` + ResumableWorkerTypesSQL + `)
		ELSE 0 END`
