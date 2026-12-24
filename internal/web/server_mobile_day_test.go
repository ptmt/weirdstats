package web

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"weirdstats/internal/storage"
)

func TestMobileActivitiesFiltersByLocalDay(t *testing.T) {
	s, store := newAutomationTestServer(t)
	for i, day := range []int{14, 15, 16} {
		start := time.Date(2025, time.May, day, 23, 30, 0, 0, time.Local)
		if _, err := store.InsertActivity(context.Background(), storage.Activity{ID: int64(700 + i), UserID: 202, Name: "Ride", Type: "Ride", StartTime: start}, nil); err != nil {
			t.Fatal(err)
		}
	}
	token, _, _ := s.issueBearerToken(202)
	get := func(day string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/mobile/activities?day="+day, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		s.MobileActivities(rec, req)
		return rec
	}
	var body mobileActivitiesResponse
	if err := json.Unmarshal(get("2025-05-15").Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Activities) != 1 || body.Activities[0].ID != 701 {
		t.Fatalf("day filter returned %+v", body.Activities)
	}
	if rec := get("nonsense"); rec.Code != 400 {
		t.Fatalf("invalid day: %d", rec.Code)
	}
}
