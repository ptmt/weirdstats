package web

import (
	"testing"

	"weirdstats/internal/storage"
)

func TestMobileActivityMetrics(t *testing.T) {
	for _, tc := range []struct {
		name                string
		activity            storage.Activity
		speed, power, climb string
	}{
		{"ride", storage.Activity{Type: "Ride", Distance: 30000, MovingTime: 3600, AveragePower: 211.6, ElevationGain: 539.7}, "30.0 km/h", "212 W", "540 m"},
		{"run uses pace", storage.Activity{Type: "Run", Distance: 10000, MovingTime: 3000}, "5:00 /km", "", ""},
		{"no distance", storage.Activity{Type: "WeightTraining", MovingTime: 3000}, "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			view := buildMobileActivityView(storage.ActivityWithStats{Activity: tc.activity})
			if view.Speed != tc.speed || view.Power != tc.power || view.Climb != tc.climb {
				t.Fatalf("got %q %q %q", view.Speed, view.Power, view.Climb)
			}
		})
	}
}
