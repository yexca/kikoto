package httpapi

import (
	"strings"

	"github.com/yexca/kikoto/backend/internal/agerating"
	"github.com/yexca/kikoto/backend/internal/codecard"
)

type remoteSourceQueryPlan struct {
	PushdownQuery  string
	PushdownClause *listSearchClause
	// FolderTerms are the conditions a source without a catalog matches all
	// at once in its index (see planFolderSourceClauses).
	FolderTerms       []codecard.Term
	PostFilterClauses []listSearchClause
	// NoMatch is a query no work of the source can match.
	NoMatch bool
	// FocusCodes are the work codes the query names; a folded card presents
	// the edition the user searched for.
	FocusCodes []string
}

func planRemoteSourceQuery(query string, sourceType string) remoteSourceQueryPlan {
	clauses := parseListSearchClauses(query)
	if len(clauses) == 0 {
		return remoteSourceQueryPlan{}
	}
	plan := planRemoteSourceClauses(clauses, sourceType)
	for _, clause := range clauses {
		if clause.Kind == "code" {
			plan.FocusCodes = append(plan.FocusCodes, clause.Value)
		}
	}
	return plan
}

func planRemoteSourceClauses(clauses []listSearchClause, sourceType string) remoteSourceQueryPlan {
	if !sourceHasCatalog(sourceType) {
		return planFolderSourceClauses(clauses)
	}
	if sourceType == sourceTypeKikoeruCompatible {
		plan := remoteSourceQueryPlan{}
		pushdown := make([]string, 0, len(clauses))
		for _, clause := range clauses {
			value := remoteSourcePushdownQuery(clause)
			if value == "" {
				plan.PostFilterClauses = append(plan.PostFilterClauses, clause)
				continue
			}
			if plan.PushdownClause == nil {
				copyClause := clause
				plan.PushdownClause = &copyClause
			}
			pushdown = append(pushdown, value)
		}
		plan.PushdownQuery = strings.Join(pushdown, " ")
		return plan
	}
	pushdownIndex := -1
	bestRank := 999
	for index, clause := range clauses {
		rank := remoteSourcePushdownRank(clause)
		if rank < bestRank {
			bestRank = rank
			pushdownIndex = index
		}
	}
	plan := remoteSourceQueryPlan{}
	for index, clause := range clauses {
		if index == pushdownIndex {
			pushdown := remoteSourcePushdownQuery(clause)
			if pushdown != "" {
				plan.PushdownQuery = pushdown
				copyClause := clause
				plan.PushdownClause = &copyClause
				continue
			}
		}
		plan.PostFilterClauses = append(plan.PostFilterClauses, clause)
	}
	return plan
}

func remoteSourcePushdownRank(clause listSearchClause) int {
	switch clause.Kind {
	case "language":
		return 0
	case "code":
		return 1
	case "circle", "voice_actor", "tag":
		return 2
	case "text":
		return 3
	case "rating_min", "sales_min", "duration_min", "duration_max", "age":
		return 4
	default:
		return 999
	}
}

func remoteSourcePushdownQuery(clause listSearchClause) string {
	switch clause.Kind {
	case "circle":
		return "$circle:" + clause.Value + "$"
	case "voice_actor":
		return "$va:" + clause.Value + "$"
	case "exclude_circle":
		return "$-circle:" + clause.Value + "$"
	case "exclude_voice_actor":
		return "$-va:" + clause.Value + "$"
	case "tag":
		return "$tag:" + clause.Value + "$"
	case "exclude_tag":
		return "$-tag:" + clause.Value + "$"
	case "rating_min":
		return "$rate:" + clause.Value + "$"
	case "sales_min":
		return "$sell:" + clause.Value + "$"
	case "duration_min":
		return "$duration:" + clause.Value + "$"
	case "duration_max":
		return "$-duration:" + clause.Value + "$"
	case "age":
		value := clause.Value
		if aliases := agerating.Aliases(value); len(aliases) > 0 {
			value = aliases[0]
		}
		return "$age:" + value + "$"
	case "language":
		return "$lang:" + clause.Value + "$"
	case "code", "text":
		return clause.Value
	default:
		return ""
	}
}

func filterRemoteWorkSummaries(works []remoteWorkSummary, clauses []listSearchClause) []remoteWorkSummary {
	result := make([]remoteWorkSummary, 0, len(works))
	for _, work := range works {
		if remoteWorkSummaryMatchesClauses(work, clauses) {
			result = append(result, work)
		}
	}
	return result
}

func remoteWorkSummaryMatchesClauses(work remoteWorkSummary, clauses []listSearchClause) bool {
	for _, clause := range clauses {
		if !remoteWorkSummaryMatchesClause(work, clause) {
			return false
		}
	}
	return true
}

func remoteWorkSummaryMatchesClause(work remoteWorkSummary, clause listSearchClause) bool {
	needle := strings.ToLower(strings.TrimSpace(clause.Value))
	if needle == "" {
		return true
	}
	switch clause.Kind {
	case "age":
		return agerating.Matches(work.AgeRating, needle)
	case "code", "circle":
		return remoteWorkSummaryMatchesTextClause(work, clause.Kind, needle)
	case "exclude_circle":
		return !remoteWorkSummaryMatchesTextClause(work, "circle", needle)
	case "tag", "exclude_tag", "voice_actor", "exclude_voice_actor", "user_tag", "exclude_user_tag":
		return remoteWorkSummaryMatchesTagClause(work, clause.Kind, needle)
	case "rating_min", "sales_min", "duration_min", "duration_max":
		return remoteWorkSummaryMatchesNumericClause(work, clause.Kind, needle)
	case "language":
		return false
	// A remote source summary carries no staff credits.
	case "staff", "author", "scenario", "illustration":
		return false
	case "exclude_staff", "exclude_author", "exclude_scenario", "exclude_illustration":
		return true
	default:
		return remoteWorkSummaryMatchesFreeText(work, needle)
	}
}

func remoteWorkSummaryMatchesTextClause(work remoteWorkSummary, kind, needle string) bool {
	switch kind {
	case "code":
		return stringSliceContainsSubstringFold(remoteWorkSummaryCodes(work), needle)
	case "circle":
		return strings.Contains(strings.ToLower(work.Circle), needle)
	default:
		return strings.Contains(strings.ToLower(work.AgeRating), needle)
	}
}

func remoteWorkSummaryMatchesTagClause(work remoteWorkSummary, kind, needle string) bool {
	var values []string
	switch kind {
	case "tag", "exclude_tag":
		values = work.Tags
	case "voice_actor", "exclude_voice_actor":
		values = work.VoiceActors
	default:
		values = work.SearchUserTags
	}
	matched := stringSliceContainsSubstringFold(values, needle)
	if kind == "exclude_tag" || kind == "exclude_voice_actor" || kind == "exclude_user_tag" {
		return !matched
	}
	return matched
}

func remoteWorkSummaryMatchesNumericClause(work remoteWorkSummary, kind, needle string) bool {
	threshold := numericListClauseValue(needle)
	switch kind {
	case "rating_min":
		return work.Rating != nil && *work.Rating >= threshold
	case "sales_min":
		return work.Sales != nil && float64(*work.Sales) >= threshold
	case "duration_min":
		return work.DurationSeconds != nil && float64(*work.DurationSeconds) >= threshold
	default:
		return work.DurationSeconds != nil && float64(*work.DurationSeconds) <= threshold
	}
}

func remoteWorkSummaryMatchesFreeText(work remoteWorkSummary, needle string) bool {
	if stringSliceContainsSubstringFold(remoteWorkSummaryCodes(work), needle) {
		return true
	}
	for _, edition := range work.Editions {
		if strings.Contains(strings.ToLower(edition.Title), needle) {
			return true
		}
	}
	return stringSliceContainsSubstringFold([]string{work.Title, work.Circle, work.ReleaseDate, work.AgeRating}, needle) ||
		stringSliceContainsSubstringFold(work.Tags, needle) || stringSliceContainsSubstringFold(work.VoiceActors, needle) ||
		stringSliceContainsSubstringFold(work.SearchUserTags, needle)
}

// remoteWorkSummaryCodes are the codes and ids a card answers to: its family
// code and every folded edition's.
func remoteWorkSummaryCodes(work remoteWorkSummary) []string {
	codes := []string{work.PrimaryCode, work.RemoteCode, work.RemoteID}
	for _, edition := range work.Editions {
		codes = append(codes, edition.RemoteCode, edition.RemoteID)
	}
	return codes
}
