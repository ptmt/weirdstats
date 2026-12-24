package web

import (
	"regexp"
	"strings"
)

var (
	compactSpeed = regexp.MustCompile(`(\d)kmh\b`)
	compactPower = regexp.MustCompile(`(\d)w\b`)
	compactPulse = regexp.MustCompile(`(\d)bpm\b`)
)

// formatMobileFactUnits writes stored summaries ("180w - 27.4kmh") in the units
// style of the rest of the app. Strava descriptions keep the compact form.
func formatMobileFactUnits(facts []ActivityMapFactView) {
	for i := range facts {
		// Names of cafes and places are not measurements.
		if facts[i].Kind != "segment" {
			continue
		}
		summary := compactSpeed.ReplaceAllString(facts[i].Summary, "$1 km/h")
		summary = compactPower.ReplaceAllString(summary, "$1 W")
		summary = compactPulse.ReplaceAllString(summary, "$1 bpm")
		facts[i].Summary = strings.ReplaceAll(summary, " - ", " · ")
	}
}
