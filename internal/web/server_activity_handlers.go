package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"weirdstats/internal/ingest"
	"weirdstats/internal/jobs"
	"weirdstats/internal/stats"
	"weirdstats/internal/storage"
)

const activityDayLayout = "2006-01-02"

func (s *Server) Activities(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/activities" {
		http.Redirect(w, r, "/activities/", http.StatusFound)
		return
	}
	if r.URL.Path != "/activities/" {
		http.NotFound(w, r)
		return
	}
	userID, ok := s.requireUserID(w, r)
	if !ok {
		return
	}
	trace := newRequestTrace("activities")
	trace.AddField("user_id", userID)
	defer trace.Log()

	selectedDayDate, selectedDay, err := parseActivityDayFilter(r)
	if err != nil {
		trace.AddField("error", "invalid_day_filter")
		http.Error(w, "invalid day filter", http.StatusBadRequest)
		return
	}
	dayFilterActive := selectedDay != ""
	if dayFilterActive {
		trace.AddField("day_filter", selectedDay)
	}
	now := time.Now()
	selectedYear := now.Year()
	if dayFilterActive && selectedDayDate.Year() <= now.Year() {
		selectedYear = selectedDayDate.Year()
	}
	if raw := r.URL.Query().Get("year"); raw != "" {
		selectedYear, err = strconv.Atoi(raw)
		if err != nil || selectedYear < 1 || selectedYear > now.Year() {
			http.Error(w, "invalid activity history year", http.StatusBadRequest)
			return
		}
	}

	stepStart := time.Now()
	cursor, err := parseActivityCursor(r.URL.Query().Get("before"))
	if err != nil {
		http.Error(w, "invalid activity cursor", 400)
		return
	}
	start, end := time.Time{}, time.Time{}
	if dayFilterActive {
		start, end = selectedDayDate, selectedDayDate.AddDate(0, 0, 1)
	}
	activities, err := s.store.ListActivitiesPage(r.Context(), userID, 101, start, end, cursor)
	nextPageURL := ""
	if len(activities) > 100 {
		activities = activities[:100]
		query := r.URL.Query()
		query.Set("before", nextActivityCursor(activities[99].Activity))
		nextPageURL = "/activities/?" + query.Encode()
	}
	trace.AddStep("list_activities", stepStart)
	if err != nil {
		trace.AddField("error", "list_activities")
		http.Error(w, "failed to load activities", http.StatusInternalServerError)
		return
	}
	trace.AddField("activities", len(activities))

	var views []ActivityView
	activityIDs := make([]int64, 0, len(activities))
	for _, activity := range activities {
		activityIDs = append(activityIDs, activity.ID)
	}
	automationCounts, err := s.store.CountTriggeredAutomations(r.Context(), userID, activityIDs)
	if err != nil {
		http.Error(w, "failed to load automation counts", 500)
		return
	}

	stepStart = time.Now()
	routePointsByActivity, err := s.store.ListActivityRoutePreviewPoints(r.Context(), activityIDs, 48)
	trace.AddStep("list_route_previews", stepStart)
	if err != nil {
		log.Printf("route preview load failed: %v", err)
		trace.AddField("route_previews_error", true)
		routePointsByActivity = map[int64][]storage.ActivityRoutePoint{}
	}

	stepStart = time.Now()
	for _, activity := range activities {
		stravaDescription, detectedFactCount := splitStoredActivityDescription(activity.Description)
		feedDescription := stravaDescription
		if feedDescription == "" {
			feedDescription = strings.TrimSpace(activity.Description)
		}
		view := ActivityView{
			ID:                activity.ID,
			Name:              activity.Name,
			Type:              activity.Type,
			StartTime:         activity.StartTime.Format("Jan 2, 2006 15:04"),
			Description:       activity.Description,
			StravaDescription: feedDescription,
			Distance:          formatDistance(activity.Distance),
			Duration:          formatDuration(activity.MovingTime),
			HasStats:          activity.HasStats,
			GPSStatus:         activity.GPSStatus,
			ProcessingLabel:   activityProcessingLabel(activity.ProcessingStatus),
			StopCount:         activity.StopCount,
			StopTotal:         formatDuration(activity.StopTotalSeconds),
			LightStops:        activity.TrafficLightStopCount,
			RoadCrossings:     activity.RoadCrossingCount,
			DetectedFactCount: detectedFactCount,
			AutomationCount:   automationCounts[activity.ID],
			PhotoURL:          activity.PhotoURL,
		}
		enrichActivityView(&view, activity.Activity)
		// The description-derived count can lag behind stored facts, so read them directly.
		if raw, _, err := s.store.GetActivityDetectedFacts(r.Context(), activity.ID); err == nil {
			view.Anomaly = feedAnomalyFromJSON(raw)
		}
		routePoints := routePointsByActivity[activity.ID]
		if len(routePoints) > 1 {
			previewPoints := make([]routePreviewPoint, 0, len(routePoints))
			for _, p := range routePoints {
				previewPoints = append(previewPoints, routePreviewPoint{
					Lat: p.Lat,
					Lon: p.Lon,
				})
			}
			pointsJSON, err := json.Marshal(previewPoints)
			if err != nil {
				log.Printf("route preview marshal failed for activity %d: %v", activity.ID, err)
				view.RoutePreviewJSON = "[]"
			} else {
				view.RoutePreviewJSON = template.JS(pointsJSON)
				view.HasRoutePreview = true
			}
		}
		if path, startX, startY, endX, endY, ok := buildRoutePreviewPath(routePoints, 188, 120, 8); ok {
			view.RoutePath = path
			view.RouteStartX = startX
			view.RouteStartY = startY
			view.RouteEndX = endX
			view.RouteEndY = endY
		}
		views = append(views, view)
	}
	trace.AddStep("build_views", stepStart)

	stepStart = time.Now()
	years, err := s.store.ListActivityYears(r.Context(), userID)
	trace.AddStep("list_activity_years", stepStart)
	if err != nil {
		log.Printf("contrib years load failed: %v", err)
		trace.AddField("activity_years_error", true)
	}
	currentYear := now.Year()
	seenYears := map[int]bool{currentYear: true}
	orderedYears := []int{currentYear}
	for _, year := range years {
		if year > 0 && year <= currentYear && !seenYears[year] {
			orderedYears = append(orderedYears, year)
			seenYears[year] = true
		}
	}
	if !seenYears[selectedYear] {
		orderedYears = append(orderedYears, selectedYear)
	}
	sort.Slice(orderedYears, func(i, j int) bool { return orderedYears[i] > orderedYears[j] })
	stepStart = time.Now()
	contribs := []ContributionData{s.buildContributionDataForYearWithSelection(r.Context(), userID, selectedYear, now, selectedDay)}
	trace.AddStep("build_contributions", stepStart)
	trace.AddField("contribution_years", len(contribs))

	selectedDayLabel := ""
	if dayFilterActive {
		selectedDayLabel = selectedDayDate.Format("Mon, Jan 2, 2006")
	}
	syncView, err := s.syncView(r.Context(), userID)
	if err != nil {
		http.Error(w, "failed to load import status", 500)
		return
	}
	data := ProfilePageData{
		NextPageURL: nextPageURL,
		PageData: PageData{
			Sync:       syncView,
			Title:      "Activities",
			Page:       "activities",
			Message:    r.URL.Query().Get("msg"),
			FooterText: "Tip: the worker runs in the background and fills in stats after ingest.",
			Strava:     s.getStravaInfo(r.Context(), userID),
			UserCount:  s.userCount(r.Context()),
		},
		Activities:        views,
		Contributions:     contribs,
		ContributionYears: orderedYears,
		AllActivitiesURL:  fmt.Sprintf("/activities/?year=%d", selectedYear),
		DayFilterActive:   dayFilterActive,
		SelectedDay:       selectedDay,
		SelectedDayLabel:  selectedDayLabel,
	}
	stepStart = time.Now()
	if err := s.templates["profile"].ExecuteTemplate(w, "base", data); err != nil {
		trace.AddStep("render_template", stepStart)
		trace.AddField("error", "render_template")
		http.Error(w, "template render failed", http.StatusInternalServerError)
		return
	}
	trace.AddStep("render_template", stepStart)
}

func parseActivityDayFilter(r *http.Request) (time.Time, string, error) {
	dayParam := strings.TrimSpace(r.URL.Query().Get("day"))
	if dayParam == "" {
		return time.Time{}, "", nil
	}
	day, err := time.ParseInLocation(activityDayLayout, dayParam, time.Local)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("parse activity day filter %q: %w", dayParam, err)
	}
	return day, day.Format(activityDayLayout), nil
}

func (s *Server) ActivityDetail(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireUserID(w, r)
	if !ok {
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/activity/")
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		http.NotFound(w, r)
		return
	}
	segments := strings.Split(path, "/")
	idStr := segments[0]
	activityID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || activityID == 0 {
		http.NotFound(w, r)
		return
	}
	if len(segments) > 1 {
		http.NotFound(w, r)
		return
	}

	trace := newRequestTrace("activity_detail")
	trace.AddField("user_id", userID)
	trace.AddField("activity_id", activityID)
	defer trace.Log()

	stepStart := time.Now()
	activity, err := s.store.GetActivityForUser(r.Context(), userID, activityID)
	trace.AddStep("get_activity", stepStart)
	if err != nil {
		trace.AddField("error", "get_activity")
		http.Error(w, "activity not found", http.StatusNotFound)
		return
	}
	automationEvents, err := s.store.ListAutomationEvents(r.Context(), userID, activityID, 0, 31)
	if err != nil {
		http.Error(w, "failed to load automation history", 500)
		return
	}
	moreAutomationHistoryURL := ""
	if len(automationEvents) > 30 {
		automationEvents = automationEvents[:30]
		moreAutomationHistoryURL = fmt.Sprintf("/automation?activity=%d#history", activityID)
	}
	automationCounts, err := s.store.CountTriggeredAutomations(r.Context(), userID, []int64{activityID})
	if err != nil {
		http.Error(w, "failed to load automation counts", 500)
		return
	}

	stepStart = time.Now()
	points, err := s.store.LoadActivityPoints(r.Context(), activityID)
	trace.AddStep("load_points", stepStart)
	if err != nil {
		trace.AddField("error", "load_points")
		http.Error(w, "failed to load points", http.StatusInternalServerError)
		return
	}

	stepStart = time.Now()
	storedStops, err := s.store.LoadActivityStops(r.Context(), activityID)
	trace.AddStep("load_stops", stepStart)
	if err != nil {
		trace.AddField("error", "load_stops")
		http.Error(w, "failed to load stops", http.StatusInternalServerError)
		return
	}
	trace.AddField("points", len(points))
	trace.AddField("stops", len(storedStops))

	stopViews := buildStopViews(storedStops)

	detectedFacts := []ActivityMapFactView{}
	detectedFactsPresent := false
	stepStart = time.Now()
	rawDetectedFactsJSON, _, err := s.store.GetActivityDetectedFacts(r.Context(), activityID)
	if err == nil {
		detectedFactsPresent = true
		if strings.TrimSpace(rawDetectedFactsJSON) != "" {
			if err := json.Unmarshal([]byte(rawDetectedFactsJSON), &detectedFacts); err != nil {
				log.Printf("detected facts cache decode failed for activity %d: %v", activityID, err)
				detectedFacts = nil
				detectedFactsPresent = false
			}
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		trace.AddStep("load_detected_facts", stepStart)
		trace.AddField("error", "load_detected_facts")
		http.Error(w, "failed to load detected facts", http.StatusInternalServerError)
		return
	}
	trace.AddStep("load_detected_facts", stepStart)
	trace.AddField("detected_facts_present", detectedFactsPresent)
	trace.AddField("detected_facts", len(detectedFacts))
	refreshRideSegmentFactSummary(detectedFacts, activity.Type, points, s.stopOpts)

	if len(detectedFacts) > 0 {
		stepStart = time.Now()
		metrics, err := s.store.ListActivityFactMetrics(r.Context(), activityID)
		if err != nil {
			log.Printf("activity fact metrics load failed for activity %d: %v", activityID, err)
		} else if len(metrics) > 0 {
			histories, err := s.store.ListUserFactMetricHistories(r.Context(), userID, 0, activity.StartTime.UTC().Year(), metrics)
			if err != nil {
				log.Printf("activity fact history load failed for activity %d: %v", activityID, err)
			} else {
				detectedFacts = applyDetectedFactRecordBadges(detectedFacts, metrics, histories, activity.StartTime.UTC().Year())
			}
		}
		trace.AddStep("decorate_fact_badges", stepStart)
	}

	type mapPoint struct {
		Lat        float64 `json:"lat"`
		Lon        float64 `json:"lon"`
		SpeedColor string  `json:"speedColor,omitempty"`
	}
	speedStyle := buildRouteSpeedStyle(points, s.stopOpts.SpeedThreshold)
	var routePoints []mapPoint
	for i, p := range points {
		point := mapPoint{Lat: p.Lat, Lon: p.Lon}
		if i > 0 {
			point.SpeedColor = speedStyle.Colors[i-1]
		}
		routePoints = append(routePoints, point)
	}

	stepStart = time.Now()
	pointsJSON, _ := json.Marshal(routePoints)
	stopsJSON, _ := json.Marshal(stopViews)
	detectedFactsJSON, _ := json.Marshal(detectedFacts)
	type speedPoint struct {
		T float64 `json:"t"`
		S float64 `json:"s"`
	}
	var speeds []speedPoint
	if len(points) > 0 {
		startTs := points[0].Time
		for _, p := range points {
			speeds = append(speeds, speedPoint{
				T: p.Time.Sub(startTs).Seconds(),
				S: p.Speed,
			})
		}
	}
	speedJSON, _ := json.Marshal(speeds)
	trace.AddStep("marshal_payloads", stepStart)

	statsSnapshot := stats.StopStats{}
	statsPresent := false
	recalculatedAt := ""
	stepStart = time.Now()
	statsSnapshot, err = s.store.GetActivityStats(r.Context(), activityID)
	if err == nil {
		statsPresent = true
		recalculatedAt = formatTimestamp(statsSnapshot.UpdatedAt)
	} else if !errors.Is(err, sql.ErrNoRows) {
		trace.AddStep("load_stats", stepStart)
		trace.AddField("error", "load_stats")
		http.Error(w, "failed to load activity stats", http.StatusInternalServerError)
		return
	}
	trace.AddStep("load_stats", stepStart)
	trace.AddField("stats_present", statsPresent)

	stopCount := len(stopViews)
	stopTotalSeconds := totalStopSeconds(stopViews)
	lightStops := countLightStops(stopViews)
	roadCrossings := countRoadCrossings(stopViews)
	if statsPresent {
		stopCount = statsSnapshot.StopCount
		stopTotalSeconds = statsSnapshot.StopTotalSeconds
		lightStops = statsSnapshot.TrafficLightStopCount
		roadCrossings = statsSnapshot.RoadCrossingCount
	}

	view := ActivityView{
		ID:                activity.ID,
		Name:              activity.Name,
		Type:              activity.Type,
		StartTime:         activity.StartTime.Format("Jan 2, 2006 15:04"),
		Distance:          formatDistance(activity.Distance),
		Duration:          formatDuration(activity.MovingTime),
		HasStats:          statsPresent,
		StopCount:         stopCount,
		StopTotal:         formatDuration(stopTotalSeconds),
		LightStops:        lightStops,
		DetectedFactCount: len(detectedFacts),
		AutomationCount:   automationCounts[activityID],
		RoadCrossings:     roadCrossings,
		RecalculatedAt:    recalculatedAt,
		FetchedAt:         formatTimestamp(activity.UpdatedAt),
	}
	enrichActivityView(&view, activity)

	stepStart = time.Now()
	dataItems := buildActivityDataItems(
		activity.Description,
		activity.Type,
		points,
		storedStops,
		statsSnapshot,
		statsPresent,
		detectedFacts,
		detectedFactsPresent,
		s.stopOpts,
		s.mapAPI != nil,
		s.overpass != nil,
	)
	trace.AddStep("build_data_items", stepStart)

	footerText := "Last recalculation: "
	if view.RecalculatedAt != "" {
		footerText += view.RecalculatedAt
	} else {
		footerText += "pending"
	}
	if view.FetchedAt != "" {
		footerText += " · Last fetch: " + view.FetchedAt
	}

	data := ActivityDetailData{
		PageData: PageData{
			Sync:       s.pageSync(r.Context(), userID),
			Title:      activity.Name,
			Page:       "activity",
			Message:    r.URL.Query().Get("msg"),
			FooterText: footerText,
			Strava:     s.getStravaInfo(r.Context(), userID),
			UserCount:  s.userCount(r.Context()),
		},
		Activity:                 view,
		AutomationHistory:        automationHistoryViews(automationEvents),
		MoreAutomationHistoryURL: moreAutomationHistoryURL,
		RidePacing:               buildRidePacingView(activity, points),
		Drafting:                 buildDraftingView(activity, points),
		Stops:                    stopViews,
		DetectedFacts:            detectedFacts,
		DataItems:                dataItems,
		RoutePointsJSON:          template.JS(pointsJSON),
		StopsJSON:                template.JS(stopsJSON),
		DetectedFactsJSON:        template.JS(detectedFactsJSON),
		SpeedSeriesJSON:          template.JS(speedJSON),
		SpeedThreshold:           s.stopOpts.SpeedThreshold,
		StopMinDuration:          formatDuration(int(s.stopOpts.MinDuration.Seconds())),
		HasRoutePoints:           len(routePoints) > 0,
		HasSpeedSeries:           len(speeds) > 0,
		HasMapSpeed:              speedStyle.Available,
		MapSpeedSlowKmh:          speedStyle.SlowKmh,
		MapSpeedFastKmh:          speedStyle.FastKmh,
	}

	stepStart = time.Now()
	if err := s.templates["activity"].ExecuteTemplate(w, "base", data); err != nil {
		trace.AddStep("render_template", stepStart)
		trace.AddField("error", "render_template")
		http.Error(w, "template render failed", http.StatusInternalServerError)
		return
	}
	trace.AddStep("render_template", stepStart)
}

// Activity dispatches to either detail view or download based on path.
func (s *Server) Activity(w http.ResponseWriter, r *http.Request) {
	if strings.HasSuffix(r.URL.Path, "/download") {
		s.DownloadActivity(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/poster.png") {
		s.ActivityPosterPNG(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/poster") {
		s.ActivityPoster(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/refresh") {
		s.RefreshActivity(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/verify-power") {
		s.VerifyActivityPower(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/drafting") {
		s.ActivityDrafting(w, r)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/apply") {
		s.ApplyActivityRules(w, r)
		return
	}
	s.ActivityDetail(w, r)
}

func (s *Server) RefreshActivity(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireUserID(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	idStr := strings.TrimPrefix(r.URL.Path, "/activity/")
	idStr = strings.TrimSuffix(idStr, "/refresh")
	activityID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || activityID == 0 {
		http.Error(w, "invalid activity id", http.StatusBadRequest)
		return
	}

	if _, err := s.store.GetActivityForUser(r.Context(), userID, activityID); err != nil {
		http.Error(w, "activity not found", http.StatusNotFound)
		return
	}
	if err := jobs.EnqueueRefreshActivity(r.Context(), s.store, activityID, userID); err != nil {
		http.Error(w, "failed to enqueue activity", http.StatusInternalServerError)
		return
	}

	redirectURL := r.Header.Get("Referer")
	if redirectURL == "" {
		redirectURL = fmt.Sprintf("/activity/%d", activityID)
	}
	http.Redirect(w, r, redirectURL, http.StatusFound)
}

func (s *Server) VerifyActivityPower(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireUserID(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	idStr := strings.TrimPrefix(r.URL.Path, "/activity/")
	idStr = strings.TrimSuffix(idStr, "/verify-power")
	activityID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || activityID == 0 {
		http.Error(w, "invalid activity id", http.StatusBadRequest)
		return
	}
	if _, err := s.store.GetActivityForUser(r.Context(), userID, activityID); err != nil {
		http.Error(w, "activity not found", http.StatusNotFound)
		return
	}
	if s.ingestor == nil {
		http.Error(w, "power source check unavailable", http.StatusServiceUnavailable)
		return
	}
	checkCtx, cancel := context.WithTimeout(ingest.ContextWithUserID(r.Context(), userID), 8*time.Second)
	defer cancel()
	if err := s.ingestor.CheckPowerSource(checkCtx, activityID); err != nil {
		log.Printf("activity %d power source check failed: %v", activityID, err)
		http.Error(w, "failed to check power source with Strava", http.StatusBadGateway)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/activity/%d", activityID), http.StatusFound)
}

func (s *Server) ActivityDrafting(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireUserID(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	idStr := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/activity/"), "/drafting")
	activityID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || activityID <= 0 {
		http.Error(w, "invalid activity id", http.StatusBadRequest)
		return
	}
	options := defaultDraftingOptions
	if raw := r.URL.Query().Get("window"); raw != "" {
		options.windowSeconds, err = strconv.Atoi(raw)
		if err != nil || options.windowSeconds < 10 || options.windowSeconds > 30 || options.windowSeconds%5 != 0 {
			http.Error(w, "invalid comparison window", http.StatusBadRequest)
			return
		}
	}
	if raw := r.URL.Query().Get("drop"); raw != "" {
		options.minDropPercent, err = strconv.Atoi(raw)
		if err != nil || options.minDropPercent < 8 || options.minDropPercent > 25 {
			http.Error(w, "invalid power drop", http.StatusBadRequest)
			return
		}
	}
	activity, err := s.store.GetActivityForUser(r.Context(), userID, activityID)
	if err != nil {
		http.Error(w, "activity not found", http.StatusNotFound)
		return
	}
	points, err := s.store.LoadActivityPoints(r.Context(), activityID)
	if err != nil {
		http.Error(w, "failed to load activity points", http.StatusInternalServerError)
		return
	}
	view := buildDraftingViewWithOptions(activity, points, options)
	if view == nil {
		http.Error(w, "draft analysis unavailable", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(view)
}

func (s *Server) DownloadActivity(w http.ResponseWriter, r *http.Request) {
	userID, ok := s.requireUserID(w, r)
	if !ok {
		return
	}

	idStr := strings.TrimPrefix(r.URL.Path, "/activity/")
	idStr = strings.TrimSuffix(idStr, "/download")
	activityID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || activityID == 0 {
		http.Error(w, "invalid activity id", http.StatusBadRequest)
		return
	}

	activity, err := s.store.GetActivityForUser(r.Context(), userID, activityID)
	if err != nil {
		http.Error(w, "activity not found", http.StatusNotFound)
		return
	}

	points, err := s.store.LoadActivityPoints(r.Context(), activityID)
	if err != nil {
		http.Error(w, "failed to load points", http.StatusInternalServerError)
		return
	}

	download := ActivityDownload{
		ID:          activity.ID,
		Type:        activity.Type,
		Name:        activity.Name,
		StartTime:   activity.StartTime,
		Description: activity.Description,
		Distance:    activity.Distance,
		MovingTime:  activity.MovingTime,
		Points:      make([]PointDownload, len(points)),
	}
	for i, p := range points {
		download.Points[i] = PointDownload{
			Lat:   p.Lat,
			Lon:   p.Lon,
			Time:  p.Time,
			Speed: p.Speed,
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="activity_%d.json"`, activityID))

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(download); err != nil {
		log.Printf("failed to encode activity download: %v", err)
	}
}
