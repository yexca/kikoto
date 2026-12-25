package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/yexca/kikoto/backend/internal/runfailure"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

type graphWorkCandidate struct {
	Code         string   `json:"code"`
	SourceID     int64    `json:"sourceId,omitempty"`
	Title        string   `json:"title,omitempty"`
	ReleaseDate  string   `json:"releaseDate,omitempty"`
	VoiceNames   []string `json:"voiceNames,omitempty"`
	MetadataTags []string `json:"metadataTags,omitempty"`
	Reason       string   `json:"reason,omitempty"`
}

type graphWorkRef struct {
	Code     string `json:"code"`
	WorkID   int64  `json:"workId"`
	SourceID int64  `json:"sourceId,omitempty"`
}

type graphPortValue struct {
	Type       string               `json:"type"`
	Text       string               `json:"text,omitempty"`
	Candidates []graphWorkCandidate `json:"candidates,omitempty"`
	WorkRefs   []graphWorkRef       `json:"workRefs,omitempty"`
}

type graphNodeExecution struct {
	Outputs map[string]graphPortValue
	// Summary adds counts to the node output for nodes whose work has no
	// downstream port, such as metadata refresh or source checks.
	Summary map[string]any
	Partial bool
	// Causes is why the parts of a partial node failed.
	Causes workflow.FailureTally
}

// executeWorkflowGraphJob runs the graph's nodes in topological order within
// this one job. Each node finishes before the next starts, and the checkpoint
// records every completed node, so a retried or resumed job continues after
// the last completed node.
func (s *Server) executeWorkflowGraphJob(ctx context.Context, job workflowJobRecord) error {
	runtime, err := s.prepareWorkflowGraphRuntime(ctx, job)
	if err != nil {
		return err
	}
	for index, nodeID := range runtime.graph.TopologicalOrder {
		if runtime.completed[nodeID] {
			continue
		}
		if err := s.executeWorkflowGraphRuntimeNode(ctx, job, index, nodeID, &runtime); err != nil {
			return err
		}
	}
	return s.finishWorkflowGraphJob(ctx, job, runtime.checkpoint, len(runtime.graph.TopologicalOrder))
}

type workflowGraphRuntime struct {
	payload    workflowGraphJobPayload
	graph      workflowGraph
	checkpoint workflowGraphCheckpoint
	completed  map[string]bool
	nodeRunIDs map[string]int64
}

func (s *Server) prepareWorkflowGraphRuntime(ctx context.Context, job workflowJobRecord) (workflowGraphRuntime, error) {
	var runtime workflowGraphRuntime
	var payload workflowGraphJobPayload
	if err := decodeWorkflowJobPayload(job.PayloadJSON, &payload); err != nil {
		logWorkflowWriteError(ctx, "fail custom workflow", job, s.failWorkflowGraphJob(ctx, job, 0, "custom workflow payload is invalid", err))
		return runtime, err
	}
	graph, err := validateWorkflowGraphDefinition(payload.DefinitionJSON)
	if err != nil {
		logWorkflowWriteError(ctx, "fail custom workflow", job, s.failWorkflowGraphJob(ctx, job, 0, "custom workflow snapshot is invalid", err))
		return runtime, err
	}
	if missing := missingWorkflowGraphPermission(payload.Permissions, workflowGraphRequiredPermissions(graph)); missing != "" {
		err := fmt.Errorf("permission snapshot is missing %s", missing)
		logWorkflowWriteError(ctx, "fail custom workflow", job, s.failWorkflowGraphJob(ctx, job, 0, "custom workflow permission snapshot is invalid", err))
		return runtime, err
	}
	checkpoint := workflowGraphCheckpoint{Outputs: map[string]map[string]graphPortValue{}, CompletedNodeIDs: []string{}}
	if err := decodeWorkflowJobCheckpointDetail(job.CheckpointJSON, &checkpoint); err != nil {
		logWorkflowWriteError(ctx, "fail custom workflow", job, s.failWorkflowGraphJob(ctx, job, 0, "custom workflow checkpoint is invalid", err))
		return runtime, err
	}
	if checkpoint.Outputs == nil {
		checkpoint.Outputs = map[string]map[string]graphPortValue{}
	}
	if checkpoint.Partial {
		// Why an earlier execution's node was partial is not kept.
		checkpoint.causes.Add("")
	}
	completed := map[string]bool{}
	for _, nodeID := range checkpoint.CompletedNodeIDs {
		completed[nodeID] = true
	}
	nodeRunIDs, err := workflow.NodeRunIDs(ctx, s.db, job.RunID)
	if err != nil {
		logWorkflowWriteError(ctx, "fail custom workflow", job, s.failWorkflowGraphJob(ctx, job, 0, "custom workflow node runs are unavailable", err))
		return runtime, err
	}
	return workflowGraphRuntime{payload: payload, graph: graph, checkpoint: checkpoint, completed: completed, nodeRunIDs: nodeRunIDs}, nil
}

func (s *Server) executeWorkflowGraphRuntimeNode(ctx context.Context, job workflowJobRecord, index int, nodeID string, runtime *workflowGraphRuntime) error {
	if err := s.ensureWorkflowRunActive(ctx, job.RunID); err != nil {
		return err
	}
	node := runtime.graph.NodesByID[nodeID]
	inputs, err := graphRuntimeNodeInputs(runtime.graph, node, runtime.checkpoint.Outputs)
	if err != nil {
		logWorkflowWriteError(ctx, "fail custom workflow", job, s.failWorkflowGraphJob(ctx, job, runtime.nodeRunIDs[nodeID], "custom workflow input resolution failed", err))
		return err
	}
	nodeRunID := runtime.nodeRunIDs[nodeID]
	if err := s.startWorkflowGraphNode(ctx, job, nodeRunID, node, inputs); err != nil {
		return err
	}
	execution, runErr := s.executeWorkflowGraphNode(ctx, job.RunID, runtime.payload, node, inputs)
	if runErr != nil {
		slog.Error("custom workflow node failed", "run_id", job.RunID, "node_id", node.ID, "node_type", node.Type, "error", runErr)
		logWorkflowWriteError(ctx, "fail custom workflow", job, s.failWorkflowGraphJob(ctx, job, nodeRunID, publicWorkflowGraphError(node.Type), runErr))
		return runErr
	}
	status := "succeeded"
	if execution.Partial {
		status = "partial"
		runtime.checkpoint.Partial = true
		runtime.checkpoint.causes.Add(execution.Causes.Code(0))
	}
	if execution.Outputs == nil {
		execution.Outputs = map[string]graphPortValue{}
	}
	if err := s.completeWorkflowGraphNode(ctx, job, nodeRunID, node, status, execution.Outputs, execution.Summary); err != nil {
		return err
	}
	runtime.checkpoint.Outputs[nodeID] = execution.Outputs
	runtime.checkpoint.CompletedNodeIDs = append(runtime.checkpoint.CompletedNodeIDs, nodeID)
	runtime.completed[nodeID] = true
	return s.updateWorkflowJobCheckpoint(ctx, job.ID, nodeID, runtime.checkpoint, index+1, len(runtime.graph.TopologicalOrder))
}

func (s *Server) startWorkflowGraphNode(ctx context.Context, job workflowJobRecord, nodeRunID int64, node workflowGraphNode, inputs map[string]graphPortValue) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	started, err := workflow.StartNodeTx(ctx, tx, job.lease(), nodeRunID, graphPortValuesSummary(inputs))
	if err != nil {
		return err
	}
	if !started {
		return errWorkflowJobLeaseLost
	}
	if err := workflow.InsertEvent(ctx, tx, job.RunID, workflow.EventSpec{
		NodeRunID: nodeRunID, JobID: job.ID, Level: "info", Type: "custom_workflow.node_started",
		Message: node.DisplayName + " started", Detail: map[string]any{"node_id": node.ID, "node_type": node.Type, "status": "running"},
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) completeWorkflowGraphNode(ctx context.Context, job workflowJobRecord, nodeRunID int64, node workflowGraphNode, status string, outputs map[string]graphPortValue, summary map[string]any) error {
	output := graphPortValuesSummary(outputs)
	for key, value := range summary {
		output[key] = value
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	recorded, err := workflow.FinishNodeTx(ctx, tx, job.lease(), workflow.NodeResult{NodeRunID: nodeRunID, Status: status, Output: output})
	if err != nil {
		return err
	}
	if !recorded {
		return errWorkflowJobLeaseLost
	}
	level := "info"
	if status == "partial" {
		level = "warn"
	}
	if err := workflow.InsertEvent(ctx, tx, job.RunID, workflow.EventSpec{
		NodeRunID: nodeRunID, JobID: job.ID, Level: level, Type: "custom_workflow.node_completed",
		Message: node.DisplayName + " " + status, Detail: map[string]any{"node_id": node.ID, "node_type": node.Type, "status": status},
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func graphRuntimeNodeInputs(graph workflowGraph, node workflowGraphNode, outputs map[string]map[string]graphPortValue) (map[string]graphPortValue, error) {
	result := map[string]graphPortValue{}
	for _, edge := range graph.IncomingByNode[node.ID] {
		sourceOutputs, ok := outputs[edge.Source]
		if !ok {
			return nil, fmt.Errorf("source node has no output: %s", edge.Source)
		}
		value, ok := sourceOutputs[edge.SourceHandle]
		if !ok {
			return nil, fmt.Errorf("source port has no output: %s.%s", edge.Source, edge.SourceHandle)
		}
		result[edge.TargetHandle] = value
	}
	return result, nil
}

func (s *Server) finishWorkflowGraphJob(ctx context.Context, job workflowJobRecord, checkpoint workflowGraphCheckpoint, total int) error {
	status, level := "succeeded", "info"
	if checkpoint.Partial {
		status, level = "partial", "warn"
	}
	_, err := s.finishClaimedJob(ctx, job, workflow.JobResult{
		Status: status, FailureCode: checkpoint.causes.Code(0), Progress: &workflow.JobProgress{Current: total, Total: total},
		Summary: map[string]any{"completed_nodes": len(checkpoint.CompletedNodeIDs), "partial": checkpoint.Partial},
	}, func(tx *sql.Tx) error {
		if err := workflow.InsertEvent(ctx, tx, job.RunID, workflow.EventSpec{
			JobID: job.ID, Level: level, Type: "custom_workflow.completed",
			Message: "Custom workflow " + status, Detail: map[string]any{"status": status},
		}); err != nil {
			return err
		}
		// Every node ran, so a partial custom workflow still counts as a
		// success on its trigger.
		return workflow.RecordTriggerResultTx(ctx, tx, job.RunID, "succeeded", "")
	})
	return err
}

func (s *Server) failWorkflowGraphJob(ctx context.Context, job workflowJobRecord, failedNodeRunID int64, message string, cause error) error {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "custom workflow failed"
	}
	_, err := s.finishRecoverableJob(ctx, job, workflow.JobResult{
		Status: "failed", ErrorMessage: message, FailureCode: runfailure.Classify(cause),
		Nodes:           []workflow.NodeResult{{NodeRunID: failedNodeRunID, ErrorMessage: message}},
		UnfinishedNodes: workflow.NodeOutcome{Status: "skipped", ErrorMessage: "Not executed because a previous node failed"},
		Summary:         map[string]any{"error": message, "failed_node_run_id": nullablePositiveInt64(failedNodeRunID)},
	}, func(tx *sql.Tx) error {
		failedNodeID, failedNodeType, err := loadWorkflowGraphFailedNode(ctx, tx, job.RunID, failedNodeRunID)
		if err != nil {
			return err
		}
		return insertWorkflowGraphFailureEvents(ctx, tx, job, failedNodeRunID, failedNodeID, failedNodeType, message)
	})
	return err
}

func loadWorkflowGraphFailedNode(ctx context.Context, tx *sql.Tx, runID, nodeRunID int64) (string, string, error) {
	if nodeRunID <= 0 {
		return "", "", nil
	}
	var nodeID, nodeType string
	err := tx.QueryRowContext(ctx, "SELECT node_id, node_type FROM workflow_node_run WHERE id = ? AND workflow_run_id = ?", nodeRunID, runID).Scan(&nodeID, &nodeType)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return nodeID, nodeType, err
}

func insertWorkflowGraphFailureEvents(ctx context.Context, tx *sql.Tx, job workflowJobRecord, failedNodeRunID int64, failedNodeID, failedNodeType, message string) error {
	if failedNodeRunID > 0 {
		if err := workflow.InsertEvent(ctx, tx, job.RunID, workflow.EventSpec{
			NodeRunID: failedNodeRunID, JobID: job.ID, Level: "error", Type: "custom_workflow.node_failed",
			Message: message, Detail: map[string]any{"node_id": failedNodeID, "node_type": failedNodeType, "status": "failed"},
		}); err != nil {
			return err
		}
	}
	var failedNodeValue any
	if failedNodeRunID > 0 {
		failedNodeValue = failedNodeRunID
	}
	if err := workflow.InsertEvent(ctx, tx, job.RunID, workflow.EventSpec{
		NodeRunID: failedNodeRunID, JobID: job.ID, Level: "error", Type: "custom_workflow.failed",
		Message: message, Detail: map[string]any{"failed_node_run_id": failedNodeValue},
	}); err != nil {
		return err
	}
	return nil
}

func publicWorkflowGraphError(nodeType string) string {
	switch nodeType {
	case "circle_catalog":
		return "circle catalog request failed"
	case "series_catalog":
		return "series catalog query failed"
	case "voice_catalog", "circle_sources":
		return "remote source operation failed"
	case "circle_metadata", "voice_metadata":
		return "metadata refresh failed"
	case "tag_works":
		return "tag assignment failed"
	default:
		return "custom workflow node failed"
	}
}
