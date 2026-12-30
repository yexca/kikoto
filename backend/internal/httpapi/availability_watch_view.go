package httpapi

import "github.com/yexca/kikoto/backend/internal/workflow"

// The Watch view the app reads.

type availabilityWatchView struct {
	ID       int64                     `json:"id"`
	SourceID *int64                    `json:"sourceId"`
	Revision int                       `json:"revision"`
	Targets  []availabilityWatchTarget `json:"targets"`
	// IndexSources are the enabled sources that only list which works their
	// server has. The watch checks them beside the remote sources, which the
	// library source list names.
	IndexSources []availabilityWatchIndexSource `json:"indexSources"`
	// Schedule is when the watch checks the pool on its own.
	Schedule workflow.IntervalSchedule `json:"schedule"`
}

type availabilityWatchIndexSource struct {
	ID          int64  `json:"id"`
	DisplayName string `json:"displayName"`
}

type availabilityWatchTarget struct {
	ID            int64  `json:"id"`
	WorkCode      string `json:"workCode"`
	Title         string `json:"title"`
	CoverURL      string `json:"coverUrl"`
	State         string `json:"state"`
	NextCheckAt   string `json:"nextCheckAt"`
	LastCheckedAt string `json:"lastCheckedAt"`
	LastStatus    string `json:"lastStatus"`
	LastError     string `json:"lastError"`
	// LastErrorCode names LastError for the app to word in its language.
	LastErrorCode     string `json:"lastErrorCode,omitempty"`
	AvailableSourceID *int64 `json:"availableSourceId"`
	// AvailableCode is the family edition a source offered.
	AvailableCode string `json:"availableCode"`
	// AvailableHasFiles is true when the available source holds the work's
	// files; without them there is nothing to open, track, or fetch there.
	AvailableHasFiles bool   `json:"availableHasFiles"`
	TrackRunID        *int64 `json:"trackRunId"`
	FetchRunID        *int64 `json:"fetchRunId"`
	// TrackRunStatus and FetchRunStatus are the status of the referenced run,
	// empty when there is none.
	TrackRunStatus string `json:"trackRunStatus"`
	FetchRunStatus string `json:"fetchRunStatus"`
	// InLibrary is true when the watched code or the edition found has files:
	// local, cached, or a tracked remote work's stream or download, the same
	// rule as a ranking's in-library works.
	InLibrary bool `json:"inLibrary"`
	// AddedAt is when the code last entered the pool.
	AddedAt string `json:"addedAt"`
	// ReleaseDate is the watched code's release date when Kikoto knows it.
	ReleaseDate string                          `json:"releaseDate"`
	Family      []availabilityWatchFamilyMember `json:"family"`
}
