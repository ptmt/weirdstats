package jobs

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"weirdstats/internal/ingest"
	"weirdstats/internal/storage"
	"weirdstats/internal/strava"
)

func TestListingBackfillsElevationForOwnedActivitiesOnly(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.UpsertStravaToken(ctx, storage.StravaToken{UserID: 11, AccessToken: "test"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour)
	for id, user := range map[int64]int64{1: 11, 2: 12} {
		if _, err = store.InsertActivity(ctx, storage.Activity{ID: id, UserID: user, Type: "Ride", Name: "old", StartTime: start}, nil); err != nil {
			t.Fatal(err)
		}
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/athlete/activities" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		at := start.UTC().Format(time.RFC3339)
		fmt.Fprintf(w, `[{"id":1,"start_date":%q,"total_elevation_gain":540.5},{"id":2,"start_date":%q,"total_elevation_gain":99}]`, at, at)
	}))
	defer upstream.Close()
	runner := Runner{Store: store, Ingestor: &ingest.Ingestor{Store: store, Strava: &strava.Client{BaseURL: upstream.URL}}}
	if err = store.RequestLatestSync(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if worked, err := runner.ProcessNext(ctx); err != nil || !worked {
		t.Fatal(worked, err)
	}
	list, err := store.ListActivitiesWithStats(ctx, 11, 10)
	if err != nil || len(list) != 1 || list[0].ElevationGain != 540.5 {
		t.Fatalf("elevation not backfilled: %+v %v", list, err)
	}
	other, err := store.GetActivity(ctx, 2)
	if err != nil || other.ElevationGain != 0 {
		t.Fatalf("another user's activity changed: %+v %v", other, err)
	}
}
