package workflow

// The runs of one task are the finished runs whose generated task_key, defined
// by migration 115, is equal: one workflow asked to do the same thing. A run
// without a key is a task of its own. They are read in the order they ended;
// a retry can finish an older run after a newer one, so ids alone do not give
// it. A cancelled run says nothing about its task and is left out.

// sameTaskSQL matches the finished runs aliased other that belong to the task
// of run. Its terms repeat those of idx_workflow_run_task, which serves it. A
// key shorter than the indexed start is compared by the index alone: reading
// the key of another run works it out from that run's whole input.
const sameTaskSQL = `substr(other.task_key, 1, 160) = substr(run.task_key, 1, 160)
   AND (length(run.task_key) < 160 OR other.task_key = run.task_key)
   AND other.task_key IS NOT NULL AND other.finished_at IS NOT NULL AND other.status IN ('succeeded', 'partial', 'failed')`

// completeTaskKeySQL is the task_key of the complete run of run's target. A
// scan, an index, a metadata sync, and a catalog refresh can cover only what
// changed or is missing, which their mode says; a scan then names the changed
// folders too. It equals run's own key for every other run.
const completeTaskKeySQL = `(run.workflow_code || ' ' || json_replace(
   json_remove(substr(run.task_key, length(run.workflow_code) + 2), '$.changed_paths'),
   '$.scan_mode', 'full', '$.mode', 'full', '$.inputs.catalogRefresh', 'full'))`

// completedTaskSQL matches the complete runs aliased other that succeeded and
// so did all that run was asked to do. A complete run that failed says nothing
// about the part, and a part that succeeded nothing about the rest. Its terms
// repeat those of the index as sameTaskSQL's do: without the list of states the
// planner reads every run that succeeded.
const completedTaskSQL = `substr(other.task_key, 1, 160) = substr(` + completeTaskKeySQL + `, 1, 160) AND other.task_key = ` + completeTaskKeySQL + `
   AND other.finished_at IS NOT NULL AND other.status IN ('succeeded', 'partial', 'failed') AND other.status = 'succeeded'`

// supersededRunSQL reports that the task's state is that of a later run: one of
// the task, or a complete one of its target, that succeeded, or one of the task
// that ended otherwise and meets seen. A success settles the task whoever asked
// for it. A failure replaces an earlier one only for a viewer it is shown to,
// which seen decides for the run aliased other; to anyone else the earlier one
// would go without a word.
func supersededRunSQL(seen string) string {
	return `(EXISTS (SELECT 1 FROM workflow_run AS other WHERE ` + sameTaskSQL + `
   AND (other.finished_at, other.id) > (run.finished_at, run.id) AND (other.status = 'succeeded' OR ` + seen + `))
   OR EXISTS (SELECT 1 FROM workflow_run AS other WHERE ` + completedTaskSQL + `
   AND (other.finished_at, other.id) > (run.finished_at, run.id)))`
}

// lastSuccessSQL is when the task of run, or a complete run of its target, last
// succeeded before run ended, as one row of finished_at and id.
const lastSuccessSQL = `(SELECT * FROM (
	SELECT * FROM (SELECT other.finished_at, other.id FROM workflow_run AS other WHERE ` + sameTaskSQL + ` AND other.status = 'succeeded'
		AND (other.finished_at, other.id) < (run.finished_at, run.id) ORDER BY other.finished_at DESC, other.id DESC LIMIT 1)
	UNION ALL SELECT * FROM (SELECT other.finished_at, other.id FROM workflow_run AS other WHERE ` + completedTaskSQL + `
		AND (other.finished_at, other.id) < (run.finished_at, run.id) ORDER BY other.finished_at DESC, other.id DESC LIMIT 1)
	UNION ALL SELECT '', 0) ORDER BY 1 DESC, 2 DESC LIMIT 1)`

// failureCountSQL counts the runs of the task that did not succeed since it, or
// a complete run of its target, last did, up to and including run. It is 0 for
// a run that did not fail. The join order finds the last success once; a
// comparison with a subquery would find it again for every run it counts.
const failureCountSQL = `CASE WHEN run.status NOT IN ('partial', 'failed') THEN 0
		WHEN run.task_key IS NULL OR run.finished_at IS NULL THEN 1
		ELSE (SELECT COUNT(*) FROM ` + lastSuccessSQL + ` AS last CROSS JOIN workflow_run AS other WHERE ` + sameTaskSQL + ` AND other.status <> 'succeeded'
			AND (other.finished_at, other.id) <= (run.finished_at, run.id)
			AND (other.finished_at, other.id) > (last.finished_at, last.id)) END`

// taskRunningAgainSQL reports that an unfinished run aliased other, which also
// meets condition, would settle run by its success: one of its task, or of a
// complete run of its target. The keys of the unfinished runs are read once for
// all runs it is asked about, which condition must not name.
func taskRunningAgainSQL(condition string) string {
	keys := `(SELECT other.task_key FROM workflow_run AS other WHERE other.status IN ('queued', 'running') AND other.task_key IS NOT NULL AND ` + condition + `)`
	return `(run.task_key IS NOT NULL AND (run.task_key IN ` + keys + ` OR ` + completeTaskKeySQL + ` IN ` + keys + `))`
}
