package httpapi

import (
	"github.com/yexca/kikoto/backend/internal/runfailure"
	"github.com/yexca/kikoto/backend/internal/workflow"
)

func voiceCatalogSourceRefreshStatus(eligibleSources, successfulSources int) string {
	if eligibleSources > 0 && successfulSources == 0 {
		return "failed"
	}
	if successfulSources < eligibleSources {
		return "partial"
	}
	return "succeeded"
}

// voiceCatalogFailure is the one reason the sources that could serve the
// refresh did not complete it.
func voiceCatalogFailure(results []voiceCatalogSourceResult) workflow.FailureCode {
	var causes workflow.FailureTally
	for _, result := range results {
		switch {
		case result.Complete, result.Status.Status == "disabled", result.Status.Status == "unsupported":
		case result.Status.Status == "misconfigured":
			causes.Add(workflow.FailureSourceMisconfigured)
		default:
			causes.Add(runfailure.ClassifySource(result.Err))
		}
	}
	return causes.Code(0)
}

func voiceCatalogSourceStatusByID(statuses []voiceCatalogSourceStatus) map[int64]voiceCatalogSourceStatus {
	result := make(map[int64]voiceCatalogSourceStatus, len(statuses))
	for _, status := range statuses {
		if status.SourceID > 0 {
			result[status.SourceID] = status
		}
	}
	return result
}

func mergeVoiceCatalogSourceStatuses(previous []voiceCatalogSourceStatus, updates []voiceCatalogSourceStatus) []voiceCatalogSourceStatus {
	updateByID := voiceCatalogSourceStatusByID(updates)
	merged := make([]voiceCatalogSourceStatus, 0, len(previous)+len(updates))
	seen := map[int64]bool{}
	for _, status := range previous {
		if update, ok := updateByID[status.SourceID]; ok {
			if len(update.Cursors) == 0 {
				update.Cursors = status.Cursors
			}
			merged = append(merged, update)
			seen[status.SourceID] = true
			continue
		}
		merged = append(merged, status)
		seen[status.SourceID] = true
	}
	for _, update := range updates {
		if update.SourceID <= 0 || seen[update.SourceID] {
			continue
		}
		merged = append(merged, update)
	}
	return merged
}
