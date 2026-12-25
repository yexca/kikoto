package httpapi

import (
	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/runfailure"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

// creatorSubscriptionExecution collects what one subscription refresh run did.
type creatorSubscriptionExecution struct {
	result   creatorSubscriptionRunResult
	catalogs []string
	metadata []string
	feed     map[int64][]string
	// watched counts the new works added to Availability Watch.
	watched int
	// failures holds each node's failures; the run lists all of them.
	failures map[string][]string
	causes   workflow.FailureTally
}

func (execution *creatorSubscriptionExecution) fail(node, message string, code workflow.FailureCode) {
	if execution.failures == nil {
		execution.failures = map[string][]string{}
	}
	execution.failures[node] = append(execution.failures[node], message)
	execution.result.Failures = append(execution.result.Failures, message)
	execution.causes.Add(code)
}

// failSeries records each series of a pulled circle catalog that could not be
// read and so keeps its stored works.
func (execution *creatorSubscriptionExecution) failSeries(circleID string, failed []dlsite.MakerSeries) {
	for _, series := range failed {
		execution.fail("catalogs", circleID+" "+series.TitleID+": series could not be read", runfailure.Classify(series.FetchErr))
	}
}
