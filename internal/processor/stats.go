package processor

import (
	"context"
	"time"

	"weirdstats/internal/gps"
	"weirdstats/internal/maps"
	"weirdstats/internal/stats"
	"weirdstats/internal/storage"
)

type StopStatsProcessor struct {
	Store    *storage.Store
	MapAPI   maps.API
	Overpass *maps.OverpassClient
	Options  gps.StopOptions
	Facts    ActivityFactPrecomputer
}

type ActivityFactPrecomputer interface {
	PrecomputeActivityFacts(ctx context.Context, activity storage.Activity, statsSnapshot stats.StopStats, points []gps.Point, stops []storage.ActivityStop) error
}

func (p *StopStatsProcessor) Process(ctx context.Context, activityID int64) error {
	if storage.HasJobContext(ctx) {
		var err error
		ctx, err = p.Store.GuardActivityContext(ctx, activityID)
		if err != nil {
			return err
		}
	}
	activity, err := p.Store.GetActivity(ctx, activityID)
	if err != nil {
		return err
	}
	points, err := p.Store.LoadActivityPoints(ctx, activityID)
	if err != nil {
		return err
	}

	stops := gps.DetectStops(points, p.Options)
	updatedAt := time.Now()
	stats := stats.StopStats{StopCount: len(stops), UpdatedAt: updatedAt}
	effortScore, effortVersion, err := computeEffort(ctx, p.Store, activity)
	if err != nil {
		return err
	}
	stats.EffortScore = effortScore
	stats.EffortVersion = effortVersion
	activityStartTime := time.Time{}
	if len(points) > 0 {
		activityStartTime = points[0].Time
	}
	// Look up all stops together; per-stop requests exhaust public map servers.
	var stopContexts []maps.StopContext
	if p.Overpass != nil && len(stops) > 0 {
		if err := p.Store.CheckActivityContext(ctx); err != nil {
			return err
		}
		places := make([]maps.LatLon, len(stops))
		for i, stop := range stops {
			places[i] = maps.LatLon{Lat: stop.Lat, Lon: stop.Lon}
		}
		if stopContexts, err = p.Overpass.FetchStopContexts(ctx, places); err != nil {
			return err
		}
	}
	client, isOverpass := p.MapAPI.(*maps.OverpassClient)
	batchedLights := isOverpass && client == p.Overpass && client != nil
	var stopRows []storage.ActivityStop
	for i, stop := range stops {
		if err := ctx.Err(); err != nil {
			return err
		}
		hasLight := false
		hasCrossing := false
		crossingRoad := ""

		stats.StopTotalSeconds += int(stop.Duration.Seconds())
		if batchedLights {
			if stopContexts[i].HasTrafficLight {
				stats.TrafficLightStopCount++
				hasLight = true
			}
		} else if p.MapAPI != nil {
			if err := p.Store.CheckActivityContext(ctx); err != nil {
				return err
			}
			var features []maps.Feature
			var err error
			if api, ok := p.MapAPI.(interface {
				NearbyFeaturesContext(context.Context, float64, float64) ([]maps.Feature, error)
			}); ok {
				features, err = api.NearbyFeaturesContext(ctx, stop.Lat, stop.Lon)
			} else {
				features, err = p.MapAPI.NearbyFeatures(stop.Lat, stop.Lon)
			}
			if err != nil {
				return err
			}
			for _, feature := range features {
				if feature.Type == maps.FeatureTrafficLight {
					stats.TrafficLightStopCount++
					hasLight = true
					break
				}
			}
		}

		if !hasLight && p.Overpass != nil {
			stopStartSeconds := stop.StartTime.Sub(activityStartTime).Seconds()
			stopEndIdx := gps.FindStopEndIndex(points, stopStartSeconds, p.Options.SpeedThreshold, 0)
			if stopEndIdx >= 0 {
				if roads := stopContexts[i].Roads; len(roads) > 0 {
					result := gps.DetectRoadCrossing(points, stopEndIdx, roads)
					if result.Crossed {
						stats.RoadCrossingCount++
						hasCrossing = true
						crossingRoad = result.RoadName
					}
				}
			}
		}

		stopRows = append(stopRows, storage.ActivityStop{
			Seq:             i,
			Lat:             stop.Lat,
			Lon:             stop.Lon,
			StartSeconds:    stop.StartTime.Sub(activityStartTime).Seconds(),
			DurationSeconds: int(stop.Duration.Seconds()),
			HasTrafficLight: hasLight,
			HasRoadCrossing: hasCrossing,
			CrossingRoad:    crossingRoad,
		})
	}

	if err := p.Store.UpsertActivityStats(ctx, activityID, stats); err != nil {
		return err
	}
	if err := p.Store.ReplaceActivityStops(ctx, activityID, stopRows, updatedAt); err != nil {
		return err
	}
	if p.Facts != nil {
		if err := p.Facts.PrecomputeActivityFacts(ctx, activity, stats, points, stopRows); err != nil {
			return err
		}
	}
	return nil
}
