package web

import (
	"crypto/hmac"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"weirdstats/internal/storage"
	"weirdstats/internal/strava"
)

type mobileAthleteView struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type mobileSessionExchangeRequest struct {
	Grant string `json:"grant"`
}

type mobileSessionExchangeResponse struct {
	AccessToken string            `json:"access_token"`
	TokenType   string            `json:"token_type"`
	ExpiresAt   int64             `json:"expires_at"`
	Athlete     mobileAthleteView `json:"athlete"`
}

type mobileMeResponse struct {
	UserID     int64             `json:"user_id"`
	Connected  bool              `json:"connected"`
	Athlete    mobileAthleteView `json:"athlete"`
	BaseURL    string            `json:"base_url,omitempty"`
	Activities string            `json:"activities_url"`
}

type mobileActivitiesResponse struct {
	History    *ContributionData    `json:"history,omitempty"`
	Years      []int                `json:"years,omitempty"`
	Sync       *SyncView            `json:"sync,omitempty"`
	NextCursor string               `json:"next_cursor,omitempty"`
	Activities []mobileActivityView `json:"activities"`
}

type mobileActivityView struct {
	ProcessingStatus  string                `json:"processing_status,omitempty"`
	Route             []routePreviewPoint   `json:"route"`
	RouteStatus       string                `json:"route_status"`
	Facts             []ActivityMapFactView `json:"facts"`
	FactsStatus       string                `json:"facts_status"`
	GPSStatus         string                `json:"gps_status,omitempty"`
	ID                int64                 `json:"id"`
	Name              string                `json:"name"`
	Type              string                `json:"type"`
	TypeLabel         string                `json:"type_label"`
	StartTime         string                `json:"start_time"`
	Distance          string                `json:"distance"`
	Duration          string                `json:"duration"`
	Speed             string                `json:"speed,omitempty"`
	Power             string                `json:"power,omitempty"`
	Climb             string                `json:"climb,omitempty"`
	StopCount         int                   `json:"stop_count"`
	LightStops        int                   `json:"light_stops"`
	RoadCrossings     int                   `json:"road_crossings"`
	DetectedFactCount int                   `json:"detected_fact_count"`
	PhotoURL          string                `json:"photo_url,omitempty"`
}

type mobileAuthStartResponse struct {
	AppOAuthURL    string `json:"app_oauth_url"`
	WebOAuthURL    string `json:"web_oauth_url"`
	CallbackScheme string `json:"callback_scheme"`
	RedirectURI    string `json:"redirect_uri"`
}

type mobileOAuthStatePayload struct {
	Kind        string `json:"kind"`
	AppRedirect string `json:"app_redirect"`
	Expires     int64  `json:"expires"`
}

const mobileOAuthStateKind = "mobile_oauth_state"

func (s *Server) requireAPIUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	userID, ok := s.currentUserID(r.Context(), r)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="weirdstats"`)
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return 0, false
	}
	return userID, true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func validMobileAppRedirect(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", false
	}
	if parsed.Scheme == "" {
		return "", false
	}
	if strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https") {
		return "", false
	}
	return parsed.String(), true
}

func (s *Server) mobileAppRedirectURL(r *http.Request) (string, bool) {
	if configured, ok := validMobileAppRedirect(s.strava.MobileAppRedirectURL); ok {
		return configured, true
	}
	return validMobileAppRedirect(r.URL.Query().Get("app_redirect"))
}

func (s *Server) mobileAuthorizeRedirectURL(r *http.Request) string {
	if configured := strings.TrimSpace(s.strava.MobileRedirectURL); configured != "" {
		return configured
	}
	scheme := "http"
	if requestIsSecure(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/connect/strava/mobile/callback"
}

func (s *Server) issueMobileOAuthState(appRedirect string) (string, error) {
	payload, err := json.Marshal(mobileOAuthStatePayload{
		Kind:        mobileOAuthStateKind,
		AppRedirect: appRedirect,
		Expires:     time.Now().Add(10 * time.Minute).Unix(),
	})
	if err != nil {
		return "", err
	}
	return encodeSignedToken(payload, s.sign(payload)), nil
}

func (s *Server) parseMobileOAuthState(value string) (mobileOAuthStatePayload, bool) {
	payloadBytes, ok := decodeAndVerifySignedToken(value, s.sign)
	if !ok {
		return mobileOAuthStatePayload{}, false
	}
	var payload mobileOAuthStatePayload
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return mobileOAuthStatePayload{}, false
	}
	if payload.Kind != mobileOAuthStateKind || payload.Expires <= time.Now().Unix() {
		return mobileOAuthStatePayload{}, false
	}
	if _, ok := validMobileAppRedirect(payload.AppRedirect); !ok {
		return mobileOAuthStatePayload{}, false
	}
	return payload, true
}

func encodeSignedToken(payload []byte, signature []byte) string {
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func decodeAndVerifySignedToken(value string, signer func([]byte) []byte) ([]byte, bool) {
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		return nil, false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, false
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, false
	}
	if !hmac.Equal(sigBytes, signer(payloadBytes)) {
		return nil, false
	}
	return payloadBytes, true
}

func (s *Server) buildMobileOAuthStart(r *http.Request, appRedirect string) (mobileAuthStartResponse, error) {
	base := s.strava.AuthBaseURL
	if base == "" {
		base = "https://www.strava.com"
	}
	webEndpoint, err := url.JoinPath(base, "/oauth/mobile/authorize")
	if err != nil {
		return mobileAuthStartResponse{}, err
	}

	state, err := s.issueMobileOAuthState(appRedirect)
	if err != nil {
		return mobileAuthStartResponse{}, err
	}
	redirectURI := s.mobileAuthorizeRedirectURL(r)
	params := url.Values{}
	params.Set("client_id", s.strava.ClientID)
	params.Set("redirect_uri", redirectURI)
	params.Set("response_type", "code")
	params.Set("state", state)
	params.Set("approval_prompt", "force")
	params.Set("scope", strava.RequestedScopes)

	webOAuthURL := webEndpoint + "?" + params.Encode()
	appParams := url.Values{}
	for key, values := range params {
		for _, value := range values {
			appParams.Add(key, value)
		}
	}

	return mobileAuthStartResponse{
		AppOAuthURL:    "strava://oauth/mobile/authorize?" + appParams.Encode(),
		WebOAuthURL:    webOAuthURL,
		CallbackScheme: "weirdstats",
		RedirectURI:    redirectURI,
	}, nil
}

func (s *Server) ConnectStravaMobile(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/connect/strava/mobile" {
		http.NotFound(w, r)
		return
	}
	if s.strava.ClientID == "" || s.strava.ClientSecret == "" {
		http.Error(w, "strava client not configured", http.StatusInternalServerError)
		return
	}
	appRedirect, ok := s.mobileAppRedirectURL(r)
	if !ok {
		http.Error(w, "mobile app redirect not configured", http.StatusInternalServerError)
		return
	}

	start, err := s.buildMobileOAuthStart(r, appRedirect)
	if err != nil {
		http.Error(w, "failed to build oauth url", http.StatusInternalServerError)
		return
	}

	if strings.EqualFold(r.URL.Query().Get("format"), "json") {
		writeJSON(w, http.StatusOK, start)
		return
	}

	http.Redirect(w, r, start.WebOAuthURL, http.StatusFound)
}

func (s *Server) StravaMobileCallback(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/connect/strava/mobile/callback" {
		http.NotFound(w, r)
		return
	}

	statePayload, ok := s.parseMobileOAuthState(r.URL.Query().Get("state"))
	if !ok {
		http.Error(w, "invalid oauth state", http.StatusBadRequest)
		return
	}
	appRedirect := statePayload.AppRedirect
	if errParam := r.URL.Query().Get("error"); errParam != "" {
		http.Redirect(w, r, appendQueryValue(appRedirect, "error", "strava_authorization_failed"), http.StatusFound)
		return
	}

	userID, err := s.connectStravaUser(r.Context(), r.URL.Query().Get("code"), r.URL.Query().Get("scope"))
	if err != nil {
		http.Redirect(w, r, appendQueryValue(appRedirect, "error", compactForLog(err.Error(), 64)), http.StatusFound)
		return
	}
	grant, expiresAt, err := s.issueMobileGrant(userID)
	if err != nil {
		http.Redirect(w, r, appendQueryValue(appRedirect, "error", "session_creation_failed"), http.StatusFound)
		return
	}

	redirectURL := appendQueryValue(appRedirect, "grant", grant)
	redirectURL = appendQueryValue(redirectURL, "expires_at", strconv.FormatInt(expiresAt.Unix(), 10))
	http.Redirect(w, r, redirectURL, http.StatusFound)
}

func (s *Server) MobileSessionExchange(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/mobile/session/exchange" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req mobileSessionExchangeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	payload, ok := s.parseSignedAuthToken(strings.TrimSpace(req.Grant), mobileGrantKind)
	if !ok {
		http.Error(w, "invalid grant", http.StatusUnauthorized)
		return
	}

	token, err := s.store.GetStravaToken(r.Context(), payload.UserID)
	if err != nil {
		http.Error(w, "unknown user", http.StatusUnauthorized)
		return
	}
	accessToken, expiresAt, err := s.issueBearerToken(payload.UserID)
	if err != nil {
		http.Error(w, "failed to issue session", http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, mobileSessionExchangeResponse{
		AccessToken: accessToken,
		TokenType:   "Bearer",
		ExpiresAt:   expiresAt.Unix(),
		Athlete:     buildMobileAthleteView(token),
	})
}

func (s *Server) MobileMe(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/mobile/me" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	userID, ok := s.requireAPIUserID(w, r)
	if !ok {
		return
	}
	token, err := s.store.GetStravaToken(r.Context(), userID)
	if err != nil {
		http.Error(w, "unknown user", http.StatusUnauthorized)
		return
	}

	writeJSON(w, http.StatusOK, mobileMeResponse{
		UserID:     userID,
		Connected:  true,
		Athlete:    buildMobileAthleteView(token),
		BaseURL:    strings.TrimRight(r.Host, "/"),
		Activities: "/api/mobile/activities",
	})
}

func (s *Server) MobileActivities(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/mobile/activities" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	userID, ok := s.requireAPIUserID(w, r)
	if !ok {
		return
	}

	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 100 {
		limit = 100
	}

	cursor, err := parseActivityCursor(r.URL.Query().Get("before"))
	if err != nil {
		http.Error(w, "invalid activity cursor", 400)
		return
	}
	start, end := time.Time{}, time.Time{}
	var history *ContributionData
	var years []int
	if raw := r.URL.Query().Get("year"); raw != "" {
		year, parseErr := strconv.Atoi(raw)
		if parseErr != nil || year < 1 || year > time.Now().Year() {
			http.Error(w, "invalid activity history year", 400)
			return
		}
		start = time.Date(year, time.January, 1, 0, 0, 0, 0, time.Local)
		end = start.AddDate(1, 0, 0)
		// Check the source error before using the shared website aggregation.
		if _, err := s.store.ListActivityTimes(r.Context(), userID, start, end); err != nil {
			http.Error(w, "failed to load activity history", 500)
			return
		}
		value := s.buildContributionDataForYear(r.Context(), userID, year, time.Now())
		history = &value
		years, err = s.store.ListActivityYears(r.Context(), userID)
		if err != nil {
			http.Error(w, "failed to load activity years", 500)
			return
		}
		found := false
		for _, y := range years {
			if y == time.Now().Year() {
				found = true
			}
		}
		if !found {
			years = append([]int{time.Now().Year()}, years...)
		}
	}
	// Same local-day filter as the website's calendar links.
	if day, _, dayErr := parseActivityDayFilter(r); dayErr != nil {
		http.Error(w, "invalid activity day", http.StatusBadRequest)
		return
	} else if !day.IsZero() {
		start, end = day, day.AddDate(0, 0, 1)
	}
	activities, err := s.store.ListActivitiesPage(r.Context(), userID, limit+1, start, end, cursor)
	nextCursor := ""
	if len(activities) > limit {
		activities = activities[:limit]
		nextCursor = nextActivityCursor(activities[limit-1].Activity)
	}
	if err != nil {
		http.Error(w, "failed to load activities", http.StatusInternalServerError)
		return
	}

	ids := make([]int64, 0, len(activities))
	for _, a := range activities {
		ids = append(ids, a.ID)
	}
	// IDs originate only from this authenticated user's scoped page.
	routes, routeErr := s.store.ListActivityRoutePreviewPoints(r.Context(), ids, 96)
	items := make([]mobileActivityView, 0, len(activities))
	for _, activity := range activities {
		item := buildMobileActivityView(activity)
		item.Route = []routePreviewPoint{}
		item.Facts = []ActivityMapFactView{}
		item.RouteStatus = "unavailable"
		if routeErr != nil {
			item.RouteStatus = "error"
		} else {
			for _, p := range routes[activity.ID] {
				item.Route = append(item.Route, routePreviewPoint{Lat: p.Lat, Lon: p.Lon})
			}
			if len(item.Route) > 1 {
				item.RouteStatus = "available"
			}
		}
		item.FactsStatus = "pending"
		raw, _, factErr := s.store.GetActivityDetectedFacts(r.Context(), activity.ID)
		if factErr != nil && factErr != sql.ErrNoRows {
			item.FactsStatus = "error"
		}
		if factErr == nil && strings.TrimSpace(raw) != "" {
			if json.Unmarshal([]byte(raw), &item.Facts) != nil {
				item.FactsStatus = "error"
				item.Facts = []ActivityMapFactView{}
			} else {
				item.FactsStatus = "available"
				formatMobileFactUnits(item.Facts)
			}
		}
		items = append(items, item)
	}
	syncView, err := s.syncView(r.Context(), userID)
	if err != nil {
		http.Error(w, "failed to load import status", 500)
		return
	}
	writeJSON(w, http.StatusOK, mobileActivitiesResponse{Activities: items, Sync: &syncView, NextCursor: nextCursor, History: history, Years: years})
}

func buildMobileAthleteView(token storage.StravaToken) mobileAthleteView {
	return mobileAthleteView{
		ID:   token.AthleteID,
		Name: strings.TrimSpace(token.AthleteName),
	}
}

func buildMobileActivityView(activity storage.ActivityWithStats) mobileActivityView {
	_, detectedFactCount := splitStoredActivityDescription(activity.Description)
	view := ActivityView{}
	enrichActivityView(&view, activity.Activity)
	// Leave out what an activity does not have, so the app shows no placeholders.
	speed, power, climb := "", "", ""
	if activity.Distance > 0 && activity.MovingTime > 0 {
		speed = strings.TrimSpace(view.PaceValue + " " + view.PaceUnit)
	}
	if view.HasPower {
		power = view.PowerValue + " " + view.PowerUnit
	}
	if gain := math.Round(activity.ElevationGain); gain > 0 {
		climb = strconv.Itoa(int(gain)) + " m"
	}
	return mobileActivityView{
		ID:                activity.ID,
		Name:              activity.Name,
		Type:              activity.Type,
		TypeLabel:         view.TypeLabel,
		StartTime:         activity.StartTime.Format("2006-01-02T15:04:05Z07:00"),
		Distance:          formatDistance(activity.Distance),
		Duration:          formatDuration(activity.MovingTime),
		Speed:             speed,
		Power:             power,
		Climb:             climb,
		StopCount:         activity.StopCount,
		LightStops:        activity.TrafficLightStopCount,
		RoadCrossings:     activity.RoadCrossingCount,
		GPSStatus:         activity.GPSStatus,
		ProcessingStatus:  activity.ProcessingStatus,
		DetectedFactCount: detectedFactCount,
		PhotoURL:          activity.PhotoURL,
	}
}
