package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yexca/kikoto/backend/internal/codecard"
	"github.com/yexca/kikoto/backend/internal/dlsite"
	"github.com/yexca/kikoto/backend/internal/metadatatags"
)

// codeCardPause is how long card fills wait after DLsite refused or failed to
// answer (see codeCardProviderFault), so browsing never keeps asking a
// provider that is limiting or refusing Kikoto, or that it cannot reach.
const codeCardPause = 5 * time.Minute

// newCodeCardFiller returns the one card fill worker: the page lane of
// describeFolderSourceCards and the source card fills of the index panel
// share it, so DLsite sees one card request at a time.
func (s *Server) newCodeCardFiller() *codecard.Filler {
	return codecard.NewFiller(s.Go, s.fillCodeCard, codeCardPause)
}

// cardMetadataState is what a page reports about the card fill of its cards
// that nothing describes yet.
type cardMetadataState struct {
	// Pending counts the cards being requested.
	Pending int `json:"pending"`
	// Failed counts the cards whose request failed a short while ago or that
	// wait for the provider pause; a retry asks again for those that failed.
	Failed int `json:"failed"`
	// RetryInSeconds is how long, by the server's clock, the provider pause
	// still holds before the cards are asked again; absent while none holds.
	RetryInSeconds int `json:"retryInSeconds,omitempty"`
}

// describeFolderSourceCards fills the cards of a source without a catalog,
// whose works are only folder names, with what Kikoto already knows about
// each code: a work in this library that a provider describes, a stored code
// card, or a catalog entry, and a cached cover. Codes nothing describes join
// the card fill, which requests them from DLsite one at a time in the
// background; the state it returns says how that fill goes for the page, and
// is nil when nothing is left to fill. retry asks again at once for the codes
// whose fill failed. Only the page shown is filled, never the whole source.
// summaries are the Library cards of the page's works, by work id, as the
// page's library state read them.
func (s *Server) describeFolderSourceCards(ctx context.Context, works []remoteWorkSummary, summaries map[int64]libraryWorkSummary, retry bool) ([]remoteWorkSummary, *cardMetadataState, error) {
	if len(works) == 0 {
		return works, nil, nil
	}
	described, err := s.describedFolderSourceWorks(ctx, works, summaries)
	if err != nil {
		return nil, nil, err
	}
	codes := make([]string, 0, len(works))
	for index, work := range works {
		if _, ok := described[index]; !ok {
			codes = append(codes, folderSourceCardCode(work))
		}
	}
	stored, err := codecard.Lookup(ctx, s.db, codes)
	if err != nil {
		return nil, nil, err
	}
	uncarded := make([]string, 0, len(codes))
	for _, code := range codes {
		if _, ok := stored[code]; !ok {
			uncarded = append(uncarded, code)
		}
	}
	catalogs, err := codecard.CatalogCards(ctx, s.db, uncarded)
	if err != nil {
		return nil, nil, err
	}
	cards := catalogs
	for code, card := range stored {
		if card.Status == codecard.StatusFound {
			cards[code] = card
		}
	}
	tags, err := codecard.TagNames(ctx, s.db, cards, s.viewerMetadataLanguages(ctx))
	if err != nil {
		return nil, nil, err
	}
	result := append(make([]remoteWorkSummary, 0, len(works)), works...)
	for index := range result {
		if summary, ok := described[index]; ok {
			applyLibraryCard(&result[index], summary)
			continue
		}
		code := folderSourceCardCode(result[index])
		if card, ok := cards[code]; ok {
			applyCodeCard(&result[index], card, tags[code])
		}
		if result[index].CoverURL == "" {
			result[index].CoverURL = s.coverURL(code)
		}
	}
	if len(uncarded) == 0 || s.cfg.IsDemo() {
		return result, nil, nil
	}
	if retry {
		s.codeCards.Retry(uncarded)
	}
	s.codeCards.Enqueue(uncarded)
	fill := s.codeCards.State(uncarded)
	state := &cardMetadataState{Pending: fill.Pending, Failed: fill.Failed}
	if fill.ResumeIn > 0 {
		// Rounded up, so a page never asks again before the pause has ended.
		state.RetryInSeconds = int((fill.ResumeIn + time.Second - 1) / time.Second)
	}
	return result, state, nil
}

// describedFolderSourceWorks returns, by card index, the Library card of each
// card's work that a provider describes, out of the Library cards the page's
// library state already read.
func (s *Server) describedFolderSourceWorks(ctx context.Context, works []remoteWorkSummary, summaries map[int64]libraryWorkSummary) (map[int]libraryWorkSummary, error) {
	ids := []int64{}
	for _, work := range works {
		if work.WorkID != nil {
			ids = append(ids, *work.WorkID)
		}
	}
	result := map[int]libraryWorkSummary{}
	if len(ids) == 0 {
		return result, nil
	}
	describedIDs, err := codecard.DescribedWorks(ctx, s.db, ids)
	if err != nil {
		return nil, err
	}
	for index, work := range works {
		if work.WorkID == nil || !describedIDs[*work.WorkID] {
			continue
		}
		if summary, ok := summaries[*work.WorkID]; ok {
			result[index] = summary
		}
	}
	return result, nil
}

// folderSourceCardCode is the code a folder card describes: the one its
// folder name carries.
func folderSourceCardCode(work remoteWorkSummary) string {
	return codecard.NormalizeCode(firstNonBlankTrimmed(work.RemoteCode, work.PrimaryCode))
}

func applyLibraryCard(work *remoteWorkSummary, summary libraryWorkSummary) {
	work.Title = firstNonBlankTrimmed(summary.Title, work.Title)
	work.CoverURL = summary.CoverURL
	work.Circle = summary.Circle
	work.AgeRating = summary.AgeRating
	if summary.ReleaseDate != nil {
		work.ReleaseDate = normalizeGraphReleaseDate(*summary.ReleaseDate)
	}
	work.Rating, work.RatingCount, work.Sales, work.Price = summary.Rating, summary.RatingCount, summary.Sales, summary.Price
	work.Tags = nonNilStrings(summary.Tags)
	work.VoiceActors = nonNilStrings(summary.VoiceActors)
}

func applyCodeCard(work *remoteWorkSummary, card codecard.Card, tags []string) {
	work.Title = firstNonBlankTrimmed(card.Title, work.Title)
	work.Circle = card.Circle
	work.AgeRating = card.AgeRating
	work.ReleaseDate = normalizeGraphReleaseDate(card.ReleaseDate)
	work.Rating, work.RatingCount, work.Sales, work.Price = card.Rating, card.RatingCount, card.Sales, card.Price
	work.Tags = nonNilStrings(tags)
	work.VoiceActors = nonNilStrings(card.VoiceActors)
}

// fillCodeCard requests one code's product from DLsite with the metadata
// sync's pacing, proxy route, and retries, saves its cover into the cover
// cache when options ask for it, and stores its card. A code DLsite does not
// list gets a not-found card, so it is not requested again. A page's cards
// always cache their cover; a source's card fill does when the administrator
// chose so. A code that has a card is asked only for a refresh, and its card
// stays until the answer replaces it: a failed request keeps it, and a found
// card DLsite no longer lists keeps what it says and is only marked fetched.
// A failure that is DLsite's rather than the code's is reported as
// codecard.ErrProviderUnavailable (see codeCardProviderFault).
func (s *Server) fillCodeCard(ctx context.Context, code string, options codecard.FillOptions) error {
	stored, err := codecard.Lookup(ctx, s.db, []string{code})
	if err != nil {
		return err
	}
	previous, carded := stored[code]
	if carded && !options.Refresh {
		return nil
	}
	// Shared metadata is stored in the original language, as a sync stores it.
	product, err := s.newDLsiteMetadataSyncer(ctx).FetchProduct(ctx, code)
	if errors.Is(err, dlsite.ErrNoProduct) {
		if carded && previous.Status == codecard.StatusFound {
			_, err := codecard.Touch(ctx, s.db, code, time.Now())
			return s.codeCardStored(err)
		}
		return s.codeCardStored(codecard.Save(ctx, s.db, codecard.Card{Code: code, Status: codecard.StatusNotFound}, time.Now()))
	}
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("code card request failed", "work_code", code, "error", err)
		}
		if dlsite.IsRefused(err) {
			// A refusal may be the code's own, so the fill checks it against
			// another code (see codecard.ErrProviderRefused).
			return errors.Join(codecard.ErrProviderRefused, err)
		}
		if codeCardProviderFault(err) {
			return errors.Join(codecard.ErrProviderUnavailable, err)
		}
		return err
	}
	card := codeCardFromProduct(code, product)
	// A cover an earlier fill cached is still the card fill's to clean up.
	card.CoverCached = previous.CoverCached
	if options.CacheCover && strings.TrimSpace(s.cfg.CacheRoot) != "" && s.providerCoverURL(code) == "" && product.CoverURL() != "" {
		// The cover is cached under the code the folder carries, which is the
		// code the card is shown for.
		product.WorkNo = code
		if err := sleepContext(ctx, durationFromSettingSeconds(s.settingFloatContext(ctx, "remote_request_delay_base_seconds", 0.5))); err != nil {
			return err
		}
		if _, err := s.dlsiteClient.DownloadCover(ctx, product, s.cfg.CacheRoot); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Warn("code card cover download failed", "work_code", code, "error", err)
		} else {
			card.CoverCached = true
		}
	}
	return s.codeCardStored(codecard.Save(ctx, s.db, card, time.Now()))
}

// codeCardProviderFault reports a failed request that says DLsite, not the
// code, is at fault, and would fail the same for every code: a rate limit, a
// refusal of this server's network, a timeout, a server error worth retrying,
// or no response at all. The card fill pauses on it instead of failing the
// code (see codecard.ErrProviderUnavailable).
func codeCardProviderFault(err error) bool {
	return dlsite.IsRateLimited(err) || dlsite.IsRefused(err) || dlsite.IsUnreachable(err) ||
		dlsite.IsTimeout(err) || dlsite.IsRetryableHTTPError(err)
}

// codeCardStored notes that a card may have changed, so the card counts are
// read again (see openListCoverageCache), and passes err on.
func (s *Server) codeCardStored(err error) error {
	if err == nil {
		s.codeCardGeneration.Add(1)
	}
	return err
}

// productSourceTags are the product's genres, one for one.
func productSourceTags(product dlsite.Product) []metadatatags.SourceTag {
	tags := make([]metadatatags.SourceTag, 0, len(product.Genres))
	for _, genre := range product.Genres {
		tags = append(tags, metadatatags.SourceTag{
			ProviderTag: metadatatags.ProviderTag{
				Name: firstNonBlankTrimmed(genre.Name, genre.NameBase), Names: map[string]string{"ja-jp": genre.NameBase},
			},
			GenreID: int64(genre.ID),
		})
	}
	return tags
}

func codeCardFromProduct(code string, product dlsite.Product) codecard.Card {
	voices := make([]string, 0, len(product.Creators["voice_by"]))
	for _, creator := range product.Creators["voice_by"] {
		voices = append(voices, creator.Name)
	}
	return codecard.Card{
		Code: code, Status: codecard.StatusFound,
		Title:       firstNonBlankTrimmed(product.ProductName, product.WorkName),
		Circle:      strings.TrimSpace(product.MakerName),
		ReleaseDate: normalizeGraphReleaseDate(product.RegistDate),
		AgeRating:   strings.TrimSpace(product.AgeCategoryString),
		Tags:        productSourceTags(product), VoiceActors: voices,
		Rating: product.RateAverage2DP, Sales: product.SalesCount, Price: product.CurrentPrice,
	}
}

// clearCodeCards deletes every code card and the covers the card fill cached
// for codes no work has.
func (s *Server) clearCodeCards(ctx context.Context) (int, error) {
	removed, covers, err := codecard.Clear(ctx, s.db)
	if err := s.codeCardStored(err); err != nil {
		return 0, err
	}
	if strings.TrimSpace(s.cfg.CacheRoot) == "" {
		return removed, nil
	}
	for _, code := range covers {
		for _, extension := range []string{".jpg", ".jpeg", ".png", ".webp"} {
			path := filepath.Join(s.cfg.CacheRoot, "cover", filepath.FromSlash(coverAssetRelativePath(code, extension)))
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				slog.Warn("remove code card cover", "work_code", code, "error", err)
			}
		}
	}
	return removed, nil
}

// describeFolderSourcePage describes a final page of a source's works when
// the source has no catalog; a catalog source's page already describes them.
// It runs after the address visibility rule, because the covers it adds are
// Kikoto's own.
func (s *Server) describeFolderSourcePage(ctx context.Context, source remoteSourceForUse, works []remoteWorkSummary, summaries map[int64]libraryWorkSummary, retry bool) ([]remoteWorkSummary, *cardMetadataState, error) {
	if sourceHasCatalog(source.SourceType) {
		return works, nil, nil
	}
	return s.describeFolderSourceCards(ctx, works, summaries, retry)
}
