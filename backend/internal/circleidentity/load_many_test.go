package circleidentity

import (
	"context"
	"slices"
	"testing"
)

// Reading several circles at once keeps each circle's aliases, external ids and
// work count its own.
func TestReadingSeveralCirclesKeepsEachCirclesOwnDetails(t *testing.T) {
	db := circleMergeDB(t)
	ctx := context.Background()
	circles, err := LoadMany(ctx, db, []int64{2, 1, 99})
	if err != nil {
		t.Fatal(err)
	}
	if len(circles) != 2 {
		t.Fatalf("loaded %d circles, want 2", len(circles))
	}
	for id, want := range map[int64]struct {
		alias, external string
		works           int
	}{
		1: {"Target alias", "RG00000000", 1},
		2: {"Source alias", "RG00000001", 2},
	} {
		circle := circles[id]
		aliases := []string{}
		for _, alias := range circle.Aliases {
			aliases = append(aliases, alias.Alias)
		}
		if circle.Code != want.external || circle.WorkCount != want.works || !slices.Equal(aliases, []string{want.alias}) || !slices.Equal(circle.ExternalIDs, []string{want.external}) {
			t.Fatalf("circle %d = %+v", id, circle)
		}
	}
}
