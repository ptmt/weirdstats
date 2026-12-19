package web

import (
	"encoding/json"
	"html/template"
	"strings"
)

// FeedAnomaly is the one unusual discovery a feed card shows in colour. The feed is
// otherwise monochrome; facts that almost every ride produces (longest segment,
// stop summary, crossings, lights) never get a grade. Keep in sync with
// ios/WeirdStats/Noir.swift (Anomaly.of).
type FeedAnomaly struct {
	Grade      string
	Title      string
	PathJSON   template.JS
	PointsJSON template.JS
}

func anomalyGrade(factID string) string {
	switch {
	case factID == weirdStatsFactCoffeeStop:
		return "tobacco"
	case factID == weirdStatsFactRouteHighlights:
		return "lagoon"
	case factID == weirdStatsFactHeartRateChange:
		return "pulse"
	case strings.HasPrefix(factID, "acceleration_"):
		return "velocity"
	case strings.HasPrefix(factID, "deceleration_"):
		return "brake"
	}
	return ""
}

func pickFeedAnomaly(facts []ActivityMapFactView) *FeedAnomaly {
	for _, fact := range facts {
		grade := anomalyGrade(fact.ID)
		if grade == "" {
			continue
		}
		anomaly := &FeedAnomaly{Grade: grade, Title: fact.Title, PathJSON: "[]", PointsJSON: "[]"}
		if len(fact.Path) > 1 {
			if raw, err := json.Marshal(fact.Path); err == nil {
				anomaly.PathJSON = template.JS(raw)
			}
		}
		if len(fact.Points) > 0 {
			points := make([]routePreviewPoint, 0, len(fact.Points))
			for _, p := range fact.Points {
				points = append(points, routePreviewPoint{Lat: p.Lat, Lon: p.Lon})
			}
			if raw, err := json.Marshal(points); err == nil {
				anomaly.PointsJSON = template.JS(raw)
			}
		}
		return anomaly
	}
	return nil
}

func feedAnomalyFromJSON(raw string) *FeedAnomaly {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var facts []ActivityMapFactView
	if err := json.Unmarshal([]byte(raw), &facts); err != nil {
		return nil
	}
	return pickFeedAnomaly(facts)
}
