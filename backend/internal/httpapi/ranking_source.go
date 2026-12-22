package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/kikoeru"
	"github.com/yexca/kikoto/backend/internal/ranking"
)

type dlsiteRankingProvider interface {
	FetchVoiceRanking(context.Context, dlsite.RankingOptions) (dlsite.RankingResult, error)
}

// rankingPuller asks DLsite for its voice rankings and a remote source for its
// popular list.
type rankingPuller struct {
	server *Server
	dlsite dlsiteRankingProvider
}

func (s *Server) executeRankingPullJob(ctx context.Context, job workflowJobRecord) error {
	return s.rankings.RunPull(ctx, job.lease(), job.PayloadJSON, rankingPuller{server: s, dlsite: s.newDLsiteClient()}, time.Now)
}

func (puller rankingPuller) Pull(ctx context.Context, list ranking.List, variant ranking.Variant) (ranking.Pull, error) {
	if list.Provider == ranking.ProviderDLsite {
		return puller.pullDLsite(ctx, list, variant)
	}
	return puller.pullRemote(ctx, list)
}

func (puller rankingPuller) pullDLsite(ctx context.Context, list ranking.List, variant ranking.Variant) (ranking.Pull, error) {
	result, err := puller.dlsite.FetchVoiceRanking(ctx, dlsite.RankingOptions{
		Period: list.Period, ReleaseWindow: variant.ReleaseWindow, Sort: variant.Sort, Year: list.Year,
	})
	if err != nil {
		return ranking.Pull{}, err
	}
	items := result.Items
	if len(items) == 0 {
		for _, code := range result.WorkCodes {
			items = append(items, dlsite.RankingItem{Code: code})
		}
	}
	pull := ranking.Pull{Items: make([]ranking.PulledItem, 0, min(len(items), list.Depth))}
	for _, item := range items {
		if len(pull.Items) >= list.Depth {
			break
		}
		pull.Items = append(pull.Items, ranking.PulledItem{Code: item.Code, Title: item.Title, Maker: item.Maker})
	}
	return pull, nil
}

func (puller rankingPuller) pullRemote(ctx context.Context, list ranking.List) (ranking.Pull, error) {
	if list.SourceID == nil {
		return ranking.Pull{}, ranking.ErrSourceUnavailable
	}
	source, err := puller.server.loadRemoteSourceForUse(ctx, *list.SourceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ranking.Pull{}, ranking.ErrSourceUnavailable
		}
		return ranking.Pull{}, err
	}
	if !sourceHasCatalog(source.SourceType) || !source.Enabled || strings.TrimSpace(source.Endpoint.APIURL) == "" {
		return ranking.Pull{}, ranking.ErrSourceUnavailable
	}
	page, err := puller.server.remoteCrawlClientForSource(ctx, source).PopularWorks(ctx, 1, list.Depth)
	if err != nil {
		puller.server.setSourceHealthOrLog(ctx, source.ID, "unavailable")
		return ranking.Pull{}, err
	}
	puller.server.setSourceHealthOrLog(ctx, source.ID, "healthy")
	works := uniqueRankingWorks(page.Works, list.Depth)
	pull := ranking.Pull{Items: make([]ranking.PulledItem, 0, len(works))}
	for _, work := range page.Works {
		if normalizedRemoteWorkCode(work) == "" {
			pull.SkippedWithoutCode++
		}
	}
	for _, work := range works {
		item := ranking.PulledItem{
			Code:         strings.ToUpper(normalizedRemoteWorkCode(work)),
			Title:        work.Title,
			RemoteWorkID: work.ID,
			CoverURL:     strings.TrimSpace(work.ThumbnailCoverURL),
		}
		if item.CoverURL == "" {
			item.CoverURL = strings.TrimSpace(work.MainCoverURL)
		}
		if work.Circle != nil {
			item.Maker = work.Circle.Name
		}
		pull.Items = append(pull.Items, item)
	}
	return pull, nil
}

// uniqueRankingWorks keeps the first appearance of each stable catalog code,
// up to limit works.
func uniqueRankingWorks(works []kikoeru.Work, limit int) []kikoeru.Work {
	result := make([]kikoeru.Work, 0, len(works))
	seen := map[string]bool{}
	for _, work := range works {
		code := normalizedRemoteWorkCode(work)
		if code == "" || seen[code] {
			continue
		}
		seen[code] = true
		result = append(result, work)
		if limit > 0 && len(result) >= limit {
			break
		}
	}
	return result
}

// requireRankingSource returns why a remote source cannot be ranked, if it
// cannot.
func (s *Server) requireRankingSource(ctx context.Context, sourceID int64) error {
	source, err := s.remoteCollectionSource(ctx, sourceID)
	if err != nil {
		return err
	}
	if !sourceHasCatalog(source.SourceType) || !source.Enabled {
		return fmt.Errorf("source is not an enabled compatible remote source")
	}
	return nil
}

// remoteCollectionSource loads a remote source named by a ranking or preset.
func (s *Server) remoteCollectionSource(ctx context.Context, sourceID int64) (remoteSourceForUse, error) {
	if sourceID <= 0 {
		return remoteSourceForUse{}, fmt.Errorf("sourceId is required")
	}
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return remoteSourceForUse{}, fmt.Errorf("source not found")
	}
	return source, err
}

// remoteSourceResourceKey names the queue resource the jobs of a remote source
// share.
func (s *Server) remoteSourceResourceKey(ctx context.Context, sourceID int64) (string, error) {
	source, err := s.loadRemoteSourceForUse(ctx, sourceID)
	if err != nil {
		return "", err
	}
	return sourceResourceKey(source.Endpoint.APIURL), nil
}
