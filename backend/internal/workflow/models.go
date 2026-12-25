package workflow

type RunRecord struct {
	PendingMetadata int64 `json:"pendingMetadata"`
	// PendingFailedMetadata counts the pending works with a retryable failure;
	// the rest are products a provider reports as not found.
	PendingFailedMetadata     int64  `json:"pendingFailedMetadata"`
	ID                        int64  `json:"id"`
	WorkflowCode              string `json:"workflowCode"`
	DisplayName               string `json:"displayName"`
	Status                    string `json:"status"`
	TriggerType               string `json:"triggerType"`
	TriggerReason             string `json:"triggerReason"`
	CreatedAt                 string `json:"createdAt"`
	StartedAt                 string `json:"startedAt"`
	FinishedAt                string `json:"finishedAt"`
	SummaryJSON               string `json:"summaryJson"`
	NodeRunCount              int64  `json:"nodeRunCount"`
	CompletedNodeRuns         int64  `json:"completedNodeRuns"`
	FailedNodeRuns            int64  `json:"failedNodeRuns"`
	SkippedNodeRuns           int64  `json:"skippedNodeRuns"`
	JobCount                  int64  `json:"jobCount"`
	CompletedJobs             int64  `json:"completedJobs"`
	FailedJobs                int64  `json:"failedJobs"`
	SkippedJobs               int64  `json:"skippedJobs"`
	ProgressBytesCurrent      int64  `json:"progressBytesCurrent"`
	ProgressBytesTotal        int64  `json:"progressBytesTotal"`
	ProgressBytesUnknownItems int64  `json:"progressBytesUnknownItems"`
	CandidateCount            int64  `json:"candidateCount"`
	PendingCandidates         int64  `json:"pendingCandidates"`
	AcceptedCandidates        int64  `json:"acceptedCandidates"`
	RejectedCandidates        int64  `json:"rejectedCandidates"`
	ReviewedAt                string `json:"reviewedAt"`
	ReviewedByUserID          *int64 `json:"reviewedByUserId"`
	DefinitionID              *int64 `json:"definitionId"`
	TriggerID                 *int64 `json:"triggerId"`
	// Subject names the one work, circle, series, voice actor, or remote
	// source a run acts on; empty for runs over many subjects.
	Subject string `json:"subject"`
	// FailureCode is why a failed or partial run did not succeed; empty for
	// other runs and when the reason is not known.
	FailureCode string `json:"failureCode"`
	// FailureCount is how many runs of the same task in a row, this one
	// included, did not succeed; 0 for a run that did not fail.
	FailureCount int64 `json:"failureCount"`
	// Retryable reports that a retry can do the run's work again; CanRetry,
	// that the viewer may start it, which the API decides.
	Retryable bool `json:"-"`
	CanRetry  bool `json:"canRetry"`
}

type RunsPage struct {
	Runs       []RunRecord   `json:"runs"`
	Page       int           `json:"page"`
	PageSize   int           `json:"pageSize"`
	Total      int64         `json:"total"`
	ViewTotals RunViewTotals `json:"viewTotals"`
	// Dismissible is how many of the attention view's runs a review ends; 0
	// for other views.
	Dismissible int64 `json:"dismissible"`
}

type RunViewTotals struct {
	Attention int64 `json:"attention"`
	History   int64 `json:"history"`
	Running   int64 `json:"running"`
	Review    int64 `json:"review"`
	Failed    int64 `json:"failed"`
	Completed int64 `json:"completed"`
}

type NodeRunRecord struct {
	ID           int64  `json:"id"`
	NodeID       string `json:"nodeId"`
	NodeType     string `json:"nodeType"`
	DisplayName  string `json:"displayName"`
	Position     int64  `json:"position"`
	Status       string `json:"status"`
	InputJSON    string `json:"inputJson"`
	OutputJSON   string `json:"outputJson"`
	ErrorMessage string `json:"errorMessage"`
	StartedAt    string `json:"startedAt"`
	FinishedAt   string `json:"finishedAt"`
	CreatedAt    string `json:"createdAt"`
}

type EventRecord struct {
	ID         int64  `json:"id"`
	RunID      int64  `json:"runId"`
	NodeRunID  *int64 `json:"nodeRunId"`
	JobID      *int64 `json:"jobId"`
	Level      string `json:"level"`
	EventType  string `json:"eventType"`
	Message    string `json:"message"`
	DetailJSON string `json:"detailJson"`
	CreatedAt  string `json:"createdAt"`
}

type CandidateRecord struct {
	ID           int64  `json:"id"`
	RunID        int64  `json:"runId"`
	NodeRunID    *int64 `json:"nodeRunId"`
	Type         string `json:"type"`
	ExternalKey  string `json:"externalKey"`
	Status       string `json:"status"`
	PayloadJSON  string `json:"payloadJson"`
	DecisionJSON string `json:"decisionJson"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

type RunDetail struct {
	RunRecord
	NodeRuns  []NodeRunRecord `json:"nodeRuns"`
	GraphJSON string          `json:"graphJson"`
}

type DefinitionRecord struct {
	ID             int64  `json:"id"`
	Code           string `json:"code"`
	DisplayName    string `json:"displayName"`
	Description    string `json:"description"`
	DefinitionJSON string `json:"definitionJson"`
	Scope          string `json:"scope"`
	Editable       bool   `json:"editable"`
	OwnerUserID    *int64 `json:"ownerUserId"`
	TriggerCount   int64  `json:"triggerCount"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

type TriggerRecord struct {
	ID                   int64   `json:"id"`
	WorkflowDefinitionID int64   `json:"workflowDefinitionId"`
	WorkflowCode         string  `json:"workflowCode"`
	DisplayName          string  `json:"displayName"`
	TriggerType          string  `json:"triggerType"`
	Enabled              bool    `json:"enabled"`
	ScheduleJSON         string  `json:"scheduleJson"`
	ConfigJSON           string  `json:"configJson"`
	NextRunAt            *string `json:"nextRunAt"`
	LastRunAt            *string `json:"lastRunAt"`
	LastSuccessAt        *string `json:"lastSuccessAt"`
	LastErrorMessage     string  `json:"lastErrorMessage"`
	CreatedAt            string  `json:"createdAt"`
	UpdatedAt            string  `json:"updatedAt"`
}
