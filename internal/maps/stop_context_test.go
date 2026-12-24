package maps

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestStopContextsUseOneRequestAndMatchNearestStop(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.Method != http.MethodPost || r.FormValue("data") == "" {
			t.Errorf("long query must be posted: %s", r.Method)
		}
		// A light and a long road beside stop 0 only. The road's nodes are far from
		// the stop, so matching must use the segment between them.
		fmt.Fprint(w, `{"elements":[
{"type":"node","id":1,"lat":52.5001,"lon":13.4,"tags":{"highway":"traffic_signals"}},
{"type":"way","id":2,"tags":{"highway":"primary","name":"Main"},"geometry":[{"lat":52.5002,"lon":13.39},{"lat":52.5002,"lon":13.41}]}]}`)
	}))
	defer server.Close()
	var stops []LatLon
	for i := 0; i < 30; i++ {
		stops = append(stops, LatLon{Lat: 52.5 + float64(i)*0.01, Lon: 13.4})
	}
	c := &OverpassClient{BaseURL: server.URL}
	got, err := c.FetchStopContexts(context.Background(), stops)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("30 stops made %d requests", hits)
	}
	if len(got) != 30 || !got[0].HasTrafficLight || len(got[0].Roads) != 1 || got[0].Roads[0].Name != "Main" {
		t.Fatalf("first stop: %+v", got[0])
	}
	if got[1].HasTrafficLight || len(got[1].Roads) != 0 {
		t.Fatalf("map data leaked to another stop: %+v", got[1])
	}
}

func TestOverpassSpacesRequestsAndReportsRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	c := &OverpassClient{BaseURL: server.URL, MinInterval: 60 * time.Millisecond}
	started := time.Now()
	var err error
	for i := 0; i < 3; i++ {
		_, err = c.runQueryWithRetry(context.Background(), "nonpersonal")
	}
	if elapsed := time.Since(started); elapsed < 120*time.Millisecond {
		t.Fatalf("requests were not spaced: %s", elapsed)
	}
	if wait, limited := RateLimited(err); !limited || wait != 90*time.Second {
		t.Fatalf("wait=%s limited=%v", wait, limited)
	}
	if _, limited := RateLimited(errors.New("other")); limited {
		t.Fatal("unrelated error reported as rate limit")
	}
}
