package sqlutil

import "time"

// timestampLayout is the form of SQLite's CURRENT_TIMESTAMP, so stored times
// compare as text.
const timestampLayout = "2006-01-02 15:04:05"

// Timestamp is a time as the database stores it, in UTC.
func Timestamp(value time.Time) string {
	return value.UTC().Format(timestampLayout)
}

// OptionalTimestamp is Timestamp for a column that may be NULL.
func OptionalTimestamp(value *time.Time) any {
	if value == nil {
		return nil
	}
	return Timestamp(*value)
}

// ParseTimestamp reads a time Timestamp or CURRENT_TIMESTAMP stored.
func ParseTimestamp(value string) (time.Time, bool) {
	parsed, err := time.ParseInLocation(timestampLayout, value, time.UTC)
	return parsed, err == nil
}
