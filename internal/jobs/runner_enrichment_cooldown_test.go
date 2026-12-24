package jobs

import (
	"context"
	"testing"
	"time"

	"weirdstats/internal/maps"
	"weirdstats/internal/storage"
)

func TestMapRateLimitPausesOtherMapJobsOnly(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.InitSchema(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.SaveProcessingPreferences(ctx, 11, storage.ProcessingPreferences{ExternalMaps: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2} {
		payload := `{"user_id":11,"activity_id":1}`
		if _, err = store.CreateJob(ctx, storage.Job{Type: JobTypeEnrichActivity, UserID: 11, ActivityID: id, Payload: payload, MaxAttempts: enrichMaxAttempts}); err != nil {
			t.Fatal(err)
		}
	}
	enricher := &failingProcessor{err: &maps.ResponseError{StatusCode: 429}}
	applier := &failingProcessor{}
	r := Runner{Store: store, Enricher: enricher, Applier: applier}
	if _, err = r.ProcessNext(ctx); err != nil {
		t.Fatal(err)
	}
	if worked, err := r.ProcessNext(ctx); err != nil || worked || enricher.calls != 1 {
		t.Fatalf("second map job ran during cooldown: worked=%v calls=%d err=%v", worked, enricher.calls, err)
	}
	if err = EnqueueApplyActivityRules(ctx, store, 3, 11); err != nil {
		t.Fatal(err)
	}
	if worked, err := r.ProcessNext(ctx); err != nil || !worked || applier.calls != 1 {
		t.Fatalf("map cooldown blocked other work: worked=%v err=%v", worked, err)
	}
}

func TestMapRetriesSpanHours(t *testing.T) {
	var total time.Duration
	for attempt := 1; attempt < enrichMaxAttempts; attempt++ {
		total += enrichRetryDelay(attempt)
	}
	if total < 12*time.Hour || total > 24*time.Hour {
		t.Fatalf("retries span %s", total)
	}
}
