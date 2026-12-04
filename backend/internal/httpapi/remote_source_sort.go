package httpapi

import "strings"

// Remote source sort names map to the order a source's API is asked for.

func remoteSourceSort(value string) (string, string) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "code":
		return "code", "id"
	case "random":
		return "random", "random"
	case "release":
		return "release", "release"
	case "rating":
		return "rating", "rate_average_2dp"
	case "sales":
		return "sales", "dl_count"
	default:
		return "recent", "create_date"
	}
}

func remoteSortDirection(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "asc") {
		return "asc"
	}
	return "desc"
}
