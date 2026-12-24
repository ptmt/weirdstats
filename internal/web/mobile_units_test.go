package web

import "testing"

func TestFormatMobileFactUnits(t *testing.T) {
	facts := []ActivityMapFactView{
		{Kind: "segment", Summary: "1h 5m - 180w - 27.4kmh"},
		{Kind: "segment", Summary: "112-160bpm in 90s (32bpm/min)"},
		{Kind: "point", Summary: "Bar 5w - Kreuzberg"},
	}
	formatMobileFactUnits(facts)
	for i, want := range []string{"1h 5m · 180 W · 27.4 km/h", "112-160 bpm in 90s (32 bpm/min)", "Bar 5w - Kreuzberg"} {
		if facts[i].Summary != want {
			t.Fatalf("got %q want %q", facts[i].Summary, want)
		}
	}
}
