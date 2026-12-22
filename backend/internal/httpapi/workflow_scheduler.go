package httpapi

import (
	"context"
	"strings"

	"github.com/yexca/kikoto/backend/internal/workflow"
)

// workflowJobCapacity is how many workflow jobs run at once, each on its own
// job worker. It stays small: SQLite admits one writer, and the jobs share the
// host's disks and network with playback.
const workflowJobCapacity = 3

// workflowScheduleWindow bounds how many queued jobs one pick reads, in queue
// order, looking for one the running jobs admit. The read lists one job per
// workflow, worker type, and resource key, so the window counts kinds of
// queued work rather than jobs.
const workflowScheduleWindow = 64

const (
	libraryFoldersScheduleKey = "library:folders"
	bulkWritesScheduleKey     = "lane:bulk"
)

// lightWriteWorkerTypes write the database only in short bursts, such as a
// download that records its progress at most a few times a second, a request
// to a remote service, or a probe of one file between small commits. Every
// other job writes
// in bulk, and two such jobs never run at once, since SQLite admits one
// writer and their writes would only take turns while slowing each other.
var lightWriteWorkerTypes = map[string]bool{
	"remote_work_fetch":     true,
	"remote_media_cache":    true,
	"remote_source_track":   true,
	"remote_bulk_action":    true,
	"metadata_family_sync":  true,
	"llm_translation":       true,
	aiTranslationWorkerType: true,
	asrWorkerType:           true,
	recordProbeWorkerType:   true,
}

// workflowSchedulePolicy admits a job beside the running ones unless they
// share a scheduling key: one run of a workflow at a time, one job per
// resource key, one job that changes, scans, or indexes library folders, and
// one job that writes the database in bulk. Database maintenance runs alone.
func workflowSchedulePolicy() workflow.SchedulePolicy {
	return workflow.SchedulePolicy{
		Capacity:  workflowJobCapacity,
		Keys:      workflowJobScheduleKeys,
		Exclusive: workflowJobRunsAlone,
	}
}

func workflowJobScheduleKeys(job workflow.JobSlot) []string {
	keys := []string{"workflow:" + job.WorkflowCode}
	if resourceKey := strings.TrimSpace(job.ResourceKey); resourceKey != "" {
		keys = append(keys, "resource:"+resourceKey)
	}
	if changesLibraryFolders(job.ResourceKey, job.WorkerType) || job.WorkerType == localMediaIndexWorkerType {
		keys = append(keys, libraryFoldersScheduleKey)
	}
	if !lightWriteWorkerTypes[job.WorkerType] {
		keys = append(keys, bulkWritesScheduleKey)
	}
	return keys
}

func workflowJobRunsAlone(job workflow.JobSlot) bool {
	return job.WorkerType == databaseOptimizeWorkerType || job.WorkerType == databaseBackupWorkerType
}

// workflowScheduleState reads the running jobs and the due queued jobs in
// queue order. A caller that claims from it holds workflowClaimMu, so no claim
// in this process commits between the read and the claim that follows it.
func (s *Server) workflowScheduleState(ctx context.Context) (running, queued []workflow.JobSlot, err error) {
	running, err = s.workflowStore.RunningJobSlots(ctx)
	if err != nil {
		return nil, nil, err
	}
	queued, err = s.workflowStore.QueuedJobSlots(ctx, workflow.QueuedJobFilter{
		LayoutScanRunOnly: s.layoutMigrationActive.Load(), Limit: workflowScheduleWindow,
	})
	return running, queued, err
}

// pickWorkflowJobLocked returns the queued job the executor claims next. The
// caller holds workflowClaimMu.
func (s *Server) pickWorkflowJobLocked(ctx context.Context) (workflow.JobSlot, bool, error) {
	running, queued, err := s.workflowScheduleState(ctx)
	if err != nil {
		return workflow.JobSlot{}, false, err
	}
	job, ok := workflowSchedulePolicy().Pick(running, queued)
	return job, ok, nil
}

// startableWorkflowJobLocked returns the queued job when the executor would
// start it now, with every free job worker claiming one in queue order. The
// caller holds workflowClaimMu.
func (s *Server) startableWorkflowJobLocked(ctx context.Context, jobID int64) (workflow.JobSlot, bool, error) {
	running, queued, err := s.workflowScheduleState(ctx)
	if err != nil {
		return workflow.JobSlot{}, false, err
	}
	for _, job := range workflowSchedulePolicy().Fill(running, queued) {
		if job.JobID == jobID {
			return job, true, nil
		}
	}
	return workflow.JobSlot{}, false, nil
}

// workflowJobShouldYield reports whether a running job that works in steps
// holds back a queued job, which then needs the job's slot or keys. A failed
// read keeps the job running.
func (s *Server) workflowJobShouldYield(ctx context.Context, jobID int64) bool {
	running, queued, err := s.workflowScheduleState(ctx)
	return err == nil && workflowSchedulePolicy().Yields(running, jobID, queued)
}

func (s *Server) claimNextQueuedWorkflowJob(ctx context.Context, runnerID string) (workflowJobRecord, bool, error) {
	s.workflowClaimMu.Lock()
	defer s.workflowClaimMu.Unlock()
	next, ok, err := s.pickWorkflowJobLocked(ctx)
	if err != nil || !ok {
		return workflowJobRecord{}, false, err
	}
	job, ok, err := s.claimWorkflowJobLocked(ctx, runnerID, next.JobID)
	if ok {
		// Another queued job may start beside this one.
		s.workflowStore.WakeJobWorker()
	}
	return job, ok, err
}

// claimWorkflowJobLocked claims the job when the running jobs still admit it
// as the claim commits. The caller holds workflowClaimMu.
func (s *Server) claimWorkflowJobLocked(ctx context.Context, runnerID string, jobID int64) (workflowJobRecord, bool, error) {
	var claimed workflow.ClaimedJob
	var ok bool
	err := withDatabaseBusyRetry(ctx, func() error {
		var err error
		claimed, ok, err = s.workflowStore.ClaimJob(ctx, runnerID, jobID, workflowSchedulePolicy())
		return err
	})
	if err != nil || !ok {
		return workflowJobRecord{}, false, err
	}
	return workflowJobRecord{
		ID: claimed.JobID, RunID: claimed.RunID, NodeRunID: claimed.NodeRunID,
		WorkerType: claimed.WorkerType, PayloadJSON: claimed.PayloadJSON, CheckpointJSON: claimed.CheckpointJSON,
		LockedBy: runnerID, ResumeCount: claimed.ResumeCount, RetryCount: claimed.RetryCount,
		MaxRetries: claimed.MaxRetries, Priority: claimed.Priority, ResourceKey: claimed.ResourceKey,
	}, true, nil
}
