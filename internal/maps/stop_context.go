package maps

import (
	"context"
	"fmt"
	"math"
	"strings"
)

const (
	stopSignalRadiusMeters = 40
	stopRoadRadiusMeters   = 30
	stopContextBatchSize   = 40
)

// StopContext is the map data around one stop.
type StopContext struct {
	HasTrafficLight bool
	Roads           []Road
}

// FetchStopContexts looks up traffic lights and roads around every stop with one
// request per batch. A city ride has dozens of stops; asking for each separately
// gets public Overpass servers to answer 429.
func (c *OverpassClient) FetchStopContexts(ctx context.Context, stops []LatLon) ([]StopContext, error) {
	contexts := make([]StopContext, 0, len(stops))
	for start := 0; start < len(stops); start += stopContextBatchSize {
		batch := stops[start:min(start+stopContextBatchSize, len(stops))]
		elements, err := c.fetchStopElements(ctx, batch)
		if err != nil {
			return nil, err
		}
		for _, stop := range batch {
			contexts = append(contexts, stopContextFromElements(stop, elements))
		}
	}
	return contexts, nil
}

func (c *OverpassClient) fetchStopElements(ctx context.Context, stops []LatLon) ([]overpassElement, error) {
	var query strings.Builder
	query.WriteString("[out:json][timeout:25];\n(\n")
	for _, stop := range stops {
		fmt.Fprintf(&query, "node(around:%d,%.6f,%.6f)[\"highway\"=\"traffic_signals\"];\n", stopSignalRadiusMeters, stop.Lat, stop.Lon)
		fmt.Fprintf(&query, "way(around:%d,%.6f,%.6f)[\"highway\"~\"%s\"];\n", stopRoadRadiusMeters, stop.Lat, stop.Lon, crossableRoads)
	}
	query.WriteString(");\nout geom;")

	ctx, cancel := context.WithTimeout(ctx, c.effectiveTimeout())
	defer cancel()
	return c.fetchWithCache(ctx, query.String())
}

func stopContextFromElements(stop LatLon, elements []overpassElement) StopContext {
	var result StopContext
	for _, el := range elements {
		if el.Tags["highway"] == "traffic_signals" {
			if metersToSegment(stop, LatLon{el.Lat, el.Lon}, LatLon{el.Lat, el.Lon}) <= stopSignalRadiusMeters {
				result.HasTrafficLight = true
			}
			continue
		}
		road, ok := roadFromElement(el)
		if !ok {
			continue
		}
		for i := 1; i < len(road.Geometry); i++ {
			if metersToSegment(stop, road.Geometry[i-1], road.Geometry[i]) <= stopRoadRadiusMeters {
				result.Roads = append(result.Roads, road)
				break
			}
		}
	}
	return result
}

func roadFromElement(el overpassElement) (Road, bool) {
	if el.Type != "way" || len(el.Geometry) < 2 {
		return Road{}, false
	}
	return Road{ID: el.ID, Name: el.Tags["name"], Highway: el.Tags["highway"], Geometry: latLonGeometry(el.Geometry)}, true
}

// metersToSegment uses a local flat projection, which is exact enough at street scale.
func metersToSegment(p, a, b LatLon) float64 {
	const metersPerDegree = 111195.0
	scale := math.Cos(p.Lat * math.Pi / 180)
	ax, ay := (a.Lon-p.Lon)*scale*metersPerDegree, (a.Lat-p.Lat)*metersPerDegree
	bx, by := (b.Lon-p.Lon)*scale*metersPerDegree, (b.Lat-p.Lat)*metersPerDegree
	dx, dy := bx-ax, by-ay
	t := 0.0
	if length := dx*dx + dy*dy; length > 0 {
		t = math.Max(0, math.Min(1, -(ax*dx+ay*dy)/length))
	}
	return math.Hypot(ax+t*dx, ay+t*dy)
}
