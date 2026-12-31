package library

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"math"
	mathrand "math/rand/v2"
	"sort"
	"strings"

	"github.com/yexca/kikoto/backend/internal/searchtext"
)

// Listed picks recommend works a catalog lists that are not in the library,
// such as the codes a DLTree index lists, with For you's Maybe like policy:
// the same affinity profile, the same score, reasons, and draw. A candidate
// is only names, a circle, voice actors, and tags, matched to the profile's
// entities by folded name; it is never a work, and a draw records nothing.

// ListedPickInterests bounds the profile entities a listed pick looks for:
// the strongest liked circles, voice actors, and tags.
const ListedPickInterests = 30

// ListedPickProfile is an account's affinity profile for listed picks.
type ListedPickProfile struct {
	profile RecommendationProfile
	config  RecommendationConfig
	// ColdStart says the profile has no feedback: picks rank by DLsite rating
	// and sales instead.
	ColdStart bool
	// Circles, Voices, and Tags are the folded names of the strongest liked
	// entities, which a candidate search matches.
	Circles, Voices, Tags []string
}

// LoadListedPickProfile reads the account's latest affinity profile. A
// library whose recommendation catalog is still preparing reads as a cold
// start.
func (s *Store) LoadListedPickProfile(ctx context.Context, userID int64) (ListedPickProfile, error) {
	snapshot, err := s.snapshotForRecommendation(ctx, userID, "")
	if errors.Is(err, ErrRecommendationNotReady) {
		return ListedPickProfile{profile: emptyRecommendationProfile(), config: s.LoadUserRecommendationConfig(ctx, userID), ColdStart: true}, nil
	}
	if err != nil {
		return ListedPickProfile{}, err
	}
	profile, err := s.loadFrozenRecommendationProfile(ctx, snapshot)
	if err != nil {
		return ListedPickProfile{}, err
	}
	result := ListedPickProfile{profile: profile, config: snapshot.Config, ColdStart: len(profile.Entities) == 0}
	type ranked struct {
		key          string
		contribution float64
	}
	strongest := []ranked{}
	for key, evidence := range profile.Entities {
		if contribution := result.contribution(key, evidence); contribution > 0 {
			strongest = append(strongest, ranked{key: key, contribution: contribution})
		}
	}
	sort.Slice(strongest, func(i, j int) bool {
		if strongest[i].contribution != strongest[j].contribution {
			return strongest[i].contribution > strongest[j].contribution
		}
		return strongest[i].key < strongest[j].key
	})
	top := map[string]bool{}
	for _, item := range strongest[:min(len(strongest), ListedPickInterests)] {
		top[item.key] = true
	}
	// A name counts only when it names one entity, as a candidate's name is
	// matched (see candidateSignals).
	names := make([]string, 0, len(profile.Names))
	for name := range profile.Names {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, nameKey := range names {
		keys := profile.Names[nameKey]
		if len(keys) != 1 || !top[keys[0]] {
			continue
		}
		kind, name, _ := strings.Cut(nameKey, ":")
		switch kind {
		case "circle":
			result.Circles = append(result.Circles, name)
		case "voice":
			result.Voices = append(result.Voices, name)
		case "tag":
			result.Tags = append(result.Tags, name)
		}
	}
	return result, nil
}

// contribution is how much one entity adds to a work's affinity, with the
// weights and tag specificity the score uses.
func (profile ListedPickProfile) contribution(key string, evidence recommendationProfileEntity) float64 {
	positive, _ := evidence.affinity(profile.config)
	kind, _, _ := strings.Cut(key, ":")
	switch kind {
	case "tag":
		return positive * evidence.Specificity * float64(profile.config.TagWeight)
	case "voice":
		return positive * float64(profile.config.VoiceWeight)
	case "circle":
		return positive * float64(profile.config.CircleWeight)
	}
	return 0
}

// CircleAffinity is how much a liked circle, by its folded name, adds to a
// work's affinity, or 0 when the profile does not like it.
func (profile ListedPickProfile) CircleAffinity(foldedName string) float64 {
	keys := profile.profile.Names["circle:"+foldedName]
	if len(keys) != 1 {
		return 0
	}
	return profile.contribution(keys[0], profile.profile.Entities[keys[0]])
}

// ListedCandidate is a listed code a pick may offer.
type ListedCandidate struct {
	Code        string
	Circle      string
	VoiceActors []string
	Tags        []string
	// Rating and Sales are DLsite's, 0 when unknown.
	Rating float64
	Sales  int
}

// ListedPick is one drawn code with its score, 0 to 100, and its reason.
type ListedPick struct {
	Code   string
	Score  int
	Reason ForYouReason
}

// features maps a candidate's names to the profile's entities, as
// candidateSignals does for a remote result.
func (profile ListedPickProfile) features(candidate ListedCandidate) []recommendationFeature {
	features := []recommendationFeature{}
	seen := map[string]bool{}
	for _, group := range []struct {
		kind  string
		names []string
	}{{"circle", []string{candidate.Circle}}, {"voice", candidate.VoiceActors}, {"tag", candidate.Tags}} {
		for _, name := range group.names {
			keys := profile.profile.Names[group.kind+":"+searchtext.Fold(name)]
			if len(keys) != 1 || seen[keys[0]] {
				continue
			}
			seen[keys[0]] = true
			if f, err := parseRecommendationFeatureKey(keys[0]); err == nil {
				features = append(features, f)
			}
		}
	}
	return features
}

// DrawListedPicks draws up to count candidates as For you's Maybe like draws
// a column: each scored by its affinity, or by rating and sales on a cold
// start, then sampled at the temperature within the circle limit. seed 0 draws
// a fresh seed. A reason names its tag by tagLanguages, or as stored when nil.
func (s *Store) DrawListedPicks(ctx context.Context, profile ListedPickProfile, candidates []ListedCandidate, count int, temperature ForYouTemperature, seed int64, tagLanguages []string) ([]ListedPick, error) {
	if seed == 0 {
		var raw [8]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return nil, err
		}
		seed = int64(binary.LittleEndian.Uint64(raw[:]) &^ (1 << 63))
	}
	pool := make([]forYouScored, 0, len(candidates))
	for index, listed := range candidates {
		// The id only tells the draw's candidates apart.
		candidate := &forYouCandidate{
			WorkID: int64(index + 1), State: recommendationFrozenState{ListeningStatus: "none"},
			Features: profile.features(listed), RatingAverage: listed.Rating, Sales: listed.Sales,
		}
		// Features only hold circles the profile knows, so the limit counts the
		// listed name.
		if circle := searchtext.Fold(listed.Circle); circle != "" {
			candidate.Circles = []string{circle}
		}
		if scored, ok := forYouMaybeLike(candidate, profile.profile, profile.config, profile.ColdStart); ok {
			pool = append(pool, scored)
		}
	}
	rng := mathrand.New(mathrand.NewPCG(uint64(seed), 0x6c6973746564))
	order := forYouSample(pool, temperature.settings(), rng)
	drawn := forYouFill(nil, order, count, forYouCircleLimit)
	if err := s.nameForYouReasons(ctx, map[ForYouColumn][]forYouScored{ForYouMaybeLike: drawn}, tagLanguages); err != nil {
		return nil, err
	}
	picks := make([]ListedPick, 0, len(drawn))
	for _, item := range drawn {
		picks = append(picks, ListedPick{
			Code:   candidates[item.candidate.WorkID-1].Code,
			Score:  int(math.Round(min(100, max(0, item.score)))),
			Reason: item.reason,
		})
	}
	return picks, nil
}
