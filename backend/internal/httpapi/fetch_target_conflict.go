package httpapi

// Why a planned file cannot take its target. The app words the code in the
// interface language; the English reason beside it is what an app that does
// not know the code shows, and a diagnostic.
const (
	// targetConflictDuplicate: another planned file takes the same target.
	targetConflictDuplicate = "duplicate_target"
	// targetConflictFolder: a folder is at the target.
	targetConflictFolder = "folder"
	// targetConflictNotFile: a link or special file is at the target.
	targetConflictNotFile = "not_a_file"
	// targetConflictBlockedPath: a file is where one of the target's folders
	// belongs.
	targetConflictBlockedPath = "blocked_path"
	// targetConflictExists: a file is already at the target.
	targetConflictExists = "exists"
	// targetConflictDifferentSize: the file at the target has another size.
	targetConflictDifferentSize = "different_size"
	// targetConflictUnknownSize: the source declares no size, so nothing
	// confirms the file at the target is the same one.
	targetConflictUnknownSize = "unknown_size"
	// targetConflictDifferentFile: the file at the target has other content.
	targetConflictDifferentFile = "different_file"
	// targetConflictUnchecked: the target could not be read.
	targetConflictUnchecked = "unchecked"
)

// markTargetConflict makes an item a conflict for the user to resolve.
func markTargetConflict(item *remoteWorkSavePlanItem, code, reason string) {
	item.TargetConflict = true
	item.TargetConflictCode = code
	item.TargetConflictReason = reason
	item.Action, item.Status = "conflict", "target_conflict"
}

// markDuplicateTarget makes an item a conflict with other, the planned file
// that takes the same target first.
func markDuplicateTarget(item *remoteWorkSavePlanItem, message, other string) {
	markTargetConflict(item, targetConflictDuplicate, message+other)
	item.TargetConflictWith = other
	item.Status = "duplicate_target"
}

func clearTargetConflict(item *remoteWorkSavePlanItem) {
	item.TargetConflict = false
	item.TargetConflictCode, item.TargetConflictReason, item.TargetConflictWith = "", "", ""
}
