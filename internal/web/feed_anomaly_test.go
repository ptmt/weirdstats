package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"weirdstats/internal/gps"
	"weirdstats/internal/storage"
)

func TestPickFeedAnomalyIgnoresRoutineFacts(t *testing.T) {
	routine := []ActivityMapFactView{{ID: weirdStatsFactLongestSegment}, {ID: weirdStatsFactStopSummary}, {ID: weirdStatsFactRoadCrossings}, {ID: weirdStatsFactTrafficLightStops}}
	if got := pickFeedAnomaly(routine); got != nil {
		t.Fatalf("routine facts graded: %+v", got)
	}
	cases := map[string]string{
		weirdStatsFactCoffeeStop:      "tobacco",
		weirdStatsFactRouteHighlights: "lagoon",
		weirdStatsFactHeartRateChange: "pulse",
		weirdStatsFactAcceleration030: "velocity",
		weirdStatsFactDeceleration400: "brake",
	}
	for id, want := range cases {
		got := pickFeedAnomaly(append(routine, ActivityMapFactView{ID: id, Title: "t", Points: []ActivityFactPoint{{Lat: 1, Lon: 2}}}))
		if got == nil || got.Grade != want {
			t.Fatalf("%s: got %+v, want %s", id, got, want)
		}
		if string(got.PointsJSON) != `[{"lat":1,"lon":2}]` || string(got.PathJSON) != "[]" {
			t.Fatalf("%s: unexpected geometry %s %s", id, got.PointsJSON, got.PathJSON)
		}
	}
	if feedAnomalyFromJSON("not json") != nil || feedAnomalyFromJSON("") != nil {
		t.Fatal("invalid stored facts must not produce an anomaly")
	}
}

func TestFeedGradesOnlyUnusualActivities(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.UpsertStravaToken(ctx, storage.StravaToken{UserID: 11, AccessToken: "fixture"}); err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(store, nil, nil, nil, gps.StopOptions{}, StravaConfig{SessionSecret: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	route := []gps.Point{{Lat: 52.50, Lon: 13.40}, {Lat: 52.51, Lon: 13.41}, {Lat: 52.52, Lon: 13.40}}
	facts := map[int64]string{
		1: `[{"id":"stop_summary","kind":"collection","title":"Stop summary","points":[{"lat":52.51,"lon":13.41}]}]`,
		2: `[{"id":"longest_segment","kind":"segment","title":"Longest segment"},{"id":"coffee_stop","kind":"point","title":"Coffee stop","points":[{"lat":52.51,"lon":13.41}]}]`,
	}
	for id, raw := range facts {
		if _, err = store.InsertActivity(ctx, storage.Activity{ID: id, UserID: 11, Type: "Ride", Name: "ride", StartTime: time.Unix(1700000000+id, 0), Distance: 12000, MovingTime: 1800}, route); err != nil {
			t.Fatal(err)
		}
		if err = store.UpsertActivityDetectedFacts(ctx, id, raw, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	cookieRec := httptest.NewRecorder()
	if err = s.setSession(cookieRec, httptest.NewRequest("GET", "/", nil), 11); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/activities/", nil)
	for _, cookie := range cookieRec.Result().Cookies() {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	s.Activities(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Count(body, "has-anomaly grade-") != 1 || !strings.Contains(body, "has-anomaly grade-tobacco") {
		t.Fatalf("expected exactly one tobacco-graded card")
	}
	if !strings.Contains(body, `data-grade="tobacco"`) || !strings.Contains(body, `<span class="anomaly-title">Coffee stop</span>`) {
		t.Fatalf("anomaly map data or tag missing")
	}
}
