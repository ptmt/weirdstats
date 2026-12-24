package strava

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Client struct {
	BaseURL      string
	AccessToken  string
	TokenSource  TokenSource
	HTTPClient   *http.Client
	Scopes       string
	ConnectionID string
	CheckAccess  func(context.Context) error
}

type APIError struct {
	StatusCode  int
	Body        string
	Method      string
	Path        string
	RequestID   string
	RateLimit   RateLimitInfo
	QuotaBucket string
}

func (e *APIError) Error() string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("strava error %d", e.StatusCode))
	if e.Method != "" || e.Path != "" {
		b.WriteString(" ")
		if e.Method != "" {
			b.WriteString(e.Method)
		}
		if e.Path != "" {
			if e.Method != "" {
				b.WriteString(" ")
			}
			b.WriteString(e.Path)
		}
	}
	if trimmed := strings.TrimSpace(e.Body); trimmed != "" {
		b.WriteString(": ")
		b.WriteString(trimmed)
	}
	if info := e.RateLimit.String(); info != "" {
		b.WriteString(" (")
		b.WriteString(info)
		b.WriteString(")")
	}
	if e.RequestID != "" {
		b.WriteString(" request_id=")
		b.WriteString(e.RequestID)
	}
	return b.String()
}

type RateLimitInfo struct {
	LimitShort     int
	LimitLong      int
	UsageShort     int
	UsageLong      int
	ReadLimitShort int
	ReadLimitLong  int
	ReadUsageShort int
	ReadUsageLong  int
	RetryAfter     time.Duration
	RetryAt        time.Time
	RetryAfterRaw  string
}

func (r RateLimitInfo) HasData() bool {
	return r.ReadLimitShort > 0 || r.ReadLimitLong > 0 || r.LimitShort >= 0 || r.LimitLong >= 0 || r.UsageShort >= 0 || r.UsageLong >= 0 ||
		r.RetryAfter > 0 || !r.RetryAt.IsZero() || r.RetryAfterRaw != ""
}

func (r RateLimitInfo) String() string {
	if !r.HasData() {
		return ""
	}
	parts := []string{"rate-limit"}
	if r.UsageShort >= 0 || r.LimitShort >= 0 {
		parts = append(parts, fmt.Sprintf("short=%s", formatUsageLimit(r.UsageShort, r.LimitShort)))
	}
	if r.UsageLong >= 0 || r.LimitLong >= 0 {
		parts = append(parts, fmt.Sprintf("long=%s", formatUsageLimit(r.UsageLong, r.LimitLong)))
	}
	if r.RetryAfter > 0 {
		parts = append(parts, fmt.Sprintf("retry-after=%s", r.RetryAfter.Truncate(time.Second)))
	} else if !r.RetryAt.IsZero() {
		parts = append(parts, fmt.Sprintf("retry-at=%s", r.RetryAt.UTC().Format(time.RFC3339)))
	} else if r.RetryAfterRaw != "" {
		parts = append(parts, fmt.Sprintf("retry-after=%s", r.RetryAfterRaw))
	}
	return strings.Join(parts, " ")
}

func formatUsageLimit(usage, limit int) string {
	usageText := "?"
	limitText := "?"
	if usage >= 0 {
		usageText = strconv.Itoa(usage)
	}
	if limit >= 0 {
		limitText = strconv.Itoa(limit)
	}
	return fmt.Sprintf("%s/%s", usageText, limitText)
}

func parseRateLimitInfo(headers http.Header) RateLimitInfo {
	info := RateLimitInfo{
		LimitShort:     -1,
		LimitLong:      -1,
		UsageShort:     -1,
		UsageLong:      -1,
		ReadLimitShort: -1, ReadLimitLong: -1, ReadUsageShort: -1, ReadUsageLong: -1,
	}
	if limitHeader := headers.Get("X-RateLimit-Limit"); limitHeader != "" {
		info.LimitShort, info.LimitLong = parseRateLimitPair(limitHeader)
	}
	if usageHeader := headers.Get("X-RateLimit-Usage"); usageHeader != "" {
		info.UsageShort, info.UsageLong = parseRateLimitPair(usageHeader)
	}
	if value := headers.Get("X-ReadRateLimit-Limit"); value != "" {
		info.ReadLimitShort, info.ReadLimitLong = parseRateLimitPair(value)
	}
	if value := headers.Get("X-ReadRateLimit-Usage"); value != "" {
		info.ReadUsageShort, info.ReadUsageLong = parseRateLimitPair(value)
	}
	if retryAfter := strings.TrimSpace(headers.Get("Retry-After")); retryAfter != "" {
		info.RetryAfterRaw = retryAfter
		if secs, err := strconv.Atoi(retryAfter); err == nil && secs > 0 {
			info.RetryAfter = time.Duration(secs) * time.Second
		} else if retryAt, err := http.ParseTime(retryAfter); err == nil {
			info.RetryAt = retryAt
		}
	}
	return info
}

func parseRateLimitPair(value string) (int, int) {
	parts := strings.Split(value, ",")
	short := -1
	long := -1
	if len(parts) > 0 {
		short = parseRateLimitValue(parts[0])
	}
	if len(parts) > 1 {
		long = parseRateLimitValue(parts[1])
	}
	return short, long
}

func parseRateLimitValue(value string) int {
	v := strings.TrimSpace(value)
	if v == "" {
		return -1
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return -1
	}
	return n
}

func newAPIError(resp *http.Response, req *http.Request, body []byte) *APIError {
	err := &APIError{
		StatusCode: resp.StatusCode,
		Body:       string(body),
		RateLimit:  parseRateLimitInfo(resp.Header),
	}
	if req != nil {
		err.Method = req.Method
		if req.URL != nil {
			err.Path = req.URL.RequestURI()
		}
	}
	if requestID := resp.Header.Get("X-Request-Id"); requestID != "" {
		err.RequestID = requestID
	} else if requestID := resp.Header.Get("X-Request-ID"); requestID != "" {
		err.RequestID = requestID
	}
	return err
}

type Activity struct {
	ID               int64
	Name             string
	Type             string
	StartDate        time.Time
	Description      string
	Distance         float64
	MovingTime       int
	ElevationGain    float64
	AveragePower     float64
	DeviceWatts      *bool
	AthleteCount     int
	AverageHeartRate float64
	Visibility       string
	Private          bool
	HideFromHome     bool
	PhotoURL         string
	Manual           bool
	Trainer          bool
}

type ActivitySummary struct {
	ID        int64
	Name      string
	Type      string
	StartDate time.Time
	// Metres climbed; the list response carries it, so imports can backfill it.
	ElevationGain float64
}

type StreamSet struct {
	LatLng         [][2]float64
	TimeOffsetsSec []int
	VelocitySmooth []float64
	Watts          []float64
	GradeSmooth    []float64
	Heartrate      []float64
}

type UpdateActivityRequest struct {
	Description  *string
	HideFromHome *bool
}

func (c *Client) GetActivity(ctx context.Context, id int64) (Activity, error) {
	var payload struct {
		ID               int64    `json:"id"`
		Name             string   `json:"name"`
		Type             string   `json:"type"`
		StartDate        string   `json:"start_date"`
		Description      string   `json:"description"`
		Distance         float64  `json:"distance"`
		MovingTime       int      `json:"moving_time"`
		ElevationGain    float64  `json:"total_elevation_gain"`
		AverageWatts     float64  `json:"average_watts"`
		DeviceWatts      *bool    `json:"device_watts"`
		AthleteCount     int      `json:"athlete_count"`
		AverageHeartrate *float64 `json:"average_heartrate"`
		Visibility       string   `json:"visibility"`
		Private          bool     `json:"private"`
		HideFromHome     bool     `json:"hide_from_home"`
		Manual           bool     `json:"manual"`
		Trainer          bool     `json:"trainer"`
		Photos           *struct {
			Primary *struct {
				URLs map[string]string `json:"urls"`
			} `json:"primary"`
		} `json:"photos"`
	}

	if err := c.getJSON(ctx, fmt.Sprintf("/activities/%d", id), nil, &payload); err != nil {
		return Activity{}, err
	}

	start, err := time.Parse(time.RFC3339, payload.StartDate)
	if err != nil {
		return Activity{}, fmt.Errorf("parse start_date: %w", err)
	}

	avgHR := 0.0
	if payload.AverageHeartrate != nil {
		avgHR = *payload.AverageHeartrate
	}

	var photoURL string
	if payload.Photos != nil && payload.Photos.Primary != nil {
		for _, size := range []string{"600", "400", "200", "100"} {
			if url, ok := payload.Photos.Primary.URLs[size]; ok {
				photoURL = url
				break
			}
		}
		if photoURL == "" {
			for _, url := range payload.Photos.Primary.URLs {
				photoURL = url
				break
			}
		}
	}

	return Activity{
		ID:               payload.ID,
		Name:             payload.Name,
		Type:             payload.Type,
		StartDate:        start,
		Description:      payload.Description,
		Distance:         payload.Distance,
		MovingTime:       payload.MovingTime,
		ElevationGain:    payload.ElevationGain,
		AveragePower:     payload.AverageWatts,
		DeviceWatts:      payload.DeviceWatts,
		AthleteCount:     payload.AthleteCount,
		AverageHeartRate: avgHR,
		Visibility:       payload.Visibility,
		Private:          payload.Private,
		HideFromHome:     payload.HideFromHome,
		PhotoURL:         photoURL,
		Manual:           payload.Manual,
		Trainer:          payload.Trainer,
	}, nil
}

func (c *Client) UpdateActivity(ctx context.Context, id int64, update UpdateActivityRequest) (Activity, error) {
	if c.CheckAccess != nil {
		if err := c.CheckAccess(ctx); err != nil {
			return Activity{}, err
		}
	}
	if c.Scopes != "" && !HasScope(c.Scopes, "activity:write") {
		return Activity{}, &PermissionError{Scope: "activity:write"}
	}
	if id == 0 {
		return Activity{}, fmt.Errorf("activity id required")
	}
	form := url.Values{}
	if update.Description != nil {
		form.Set("description", *update.Description)
	}
	if update.HideFromHome != nil {
		form.Set("hide_from_home", strconv.FormatBool(*update.HideFromHome))
	}
	if len(form) == 0 {
		return Activity{}, fmt.Errorf("no updates specified")
	}

	base := c.BaseURL
	if base == "" {
		base = "https://www.strava.com/api/v3"
	}
	endpoint, err := url.JoinPath(base, "/activities", fmt.Sprintf("%d", id))
	if err != nil {
		return Activity{}, err
	}

	logRequest(http.MethodPut, endpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return Activity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	token := c.AccessToken
	if token == "" && c.TokenSource != nil {
		token, err = c.TokenSource.GetAccessToken(ctx)
		if err != nil {
			return Activity{}, err
		}
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := c.HTTPClient
	if client == nil {
		client = defaultHTTPClient
	}

	resp, err := client.Do(req)
	if err != nil {
		return Activity{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return Activity{}, newAPIError(resp, req, body)
	}

	var payload struct {
		ID           int64  `json:"id"`
		Description  string `json:"description"`
		Visibility   string `json:"visibility"`
		Private      bool   `json:"private"`
		HideFromHome bool   `json:"hide_from_home"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return Activity{}, err
	}

	return Activity{
		ID:           payload.ID,
		Description:  payload.Description,
		Visibility:   payload.Visibility,
		Private:      payload.Private,
		HideFromHome: payload.HideFromHome,
	}, nil
}

func (c *Client) GetStreams(ctx context.Context, id int64) (StreamSet, error) {
	params := url.Values{}
	params.Set("keys", "latlng,time,velocity_smooth,watts,grade_smooth,heartrate")
	params.Set("key_by_type", "true")

	var payload map[string]struct {
		Data []json.RawMessage `json:"data"`
	}

	if err := c.getJSON(ctx, fmt.Sprintf("/activities/%d/streams", id), params, &payload); err != nil {
		return StreamSet{}, err
	}

	var streams StreamSet
	for _, entry := range payload["latlng"].Data {
		var coords []float64
		if err := json.Unmarshal(entry, &coords); err != nil {
			return StreamSet{}, fmt.Errorf("parse latlng: %w", err)
		}
		if len(coords) != 2 {
			return StreamSet{}, fmt.Errorf("latlng entry has %d values", len(coords))
		}
		streams.LatLng = append(streams.LatLng, [2]float64{coords[0], coords[1]})
	}

	for _, entry := range payload["time"].Data {
		var v int
		if err := json.Unmarshal(entry, &v); err != nil {
			return StreamSet{}, fmt.Errorf("parse time: %w", err)
		}
		streams.TimeOffsetsSec = append(streams.TimeOffsetsSec, v)
	}

	for _, entry := range payload["velocity_smooth"].Data {
		var v float64
		if err := json.Unmarshal(entry, &v); err != nil {
			return StreamSet{}, fmt.Errorf("parse velocity_smooth: %w", err)
		}
		streams.VelocitySmooth = append(streams.VelocitySmooth, v)
	}

	for _, entry := range payload["watts"].Data {
		var v float64
		if err := json.Unmarshal(entry, &v); err != nil {
			return StreamSet{}, fmt.Errorf("parse watts: %w", err)
		}
		streams.Watts = append(streams.Watts, v)
	}

	for _, entry := range payload["grade_smooth"].Data {
		var v float64
		if err := json.Unmarshal(entry, &v); err != nil {
			return StreamSet{}, fmt.Errorf("parse grade_smooth: %w", err)
		}
		streams.GradeSmooth = append(streams.GradeSmooth, v)
	}

	for _, entry := range payload["heartrate"].Data {
		var v float64
		if err := json.Unmarshal(entry, &v); err != nil {
			return StreamSet{}, fmt.Errorf("parse heartrate: %w", err)
		}
		streams.Heartrate = append(streams.Heartrate, v)
	}

	return streams, nil
}

func (c *Client) ListActivities(ctx context.Context, after, before time.Time, page, perPage int) ([]ActivitySummary, error) {
	params := url.Values{}
	if !after.IsZero() {
		params.Set("after", fmt.Sprintf("%d", after.Unix()))
	}
	if !before.IsZero() {
		params.Set("before", fmt.Sprintf("%d", before.Unix()))
	}
	if page > 0 {
		params.Set("page", fmt.Sprintf("%d", page))
	}
	if perPage > 0 {
		params.Set("per_page", fmt.Sprintf("%d", perPage))
	}

	var payload []struct {
		ID            int64   `json:"id"`
		Name          string  `json:"name"`
		Type          string  `json:"type"`
		StartDate     string  `json:"start_date"`
		ElevationGain float64 `json:"total_elevation_gain"`
	}

	if err := c.getJSON(ctx, "/athlete/activities", params, &payload); err != nil {
		return nil, err
	}

	activities := make([]ActivitySummary, 0, len(payload))
	for _, p := range payload {
		start, err := time.Parse(time.RFC3339, p.StartDate)
		if err != nil {
			return nil, fmt.Errorf("parse start_date: %w", err)
		}
		activities = append(activities, ActivitySummary{
			ID:            p.ID,
			Name:          p.Name,
			Type:          p.Type,
			StartDate:     start,
			ElevationGain: p.ElevationGain,
		})
	}

	return activities, nil
}

func (c *Client) getJSON(ctx context.Context, path string, params url.Values, target interface{}) error {
	if c.CheckAccess != nil {
		if err := c.CheckAccess(ctx); err != nil {
			return err
		}
	}
	base := c.BaseURL
	if base == "" {
		base = "https://www.strava.com/api/v3"
	}

	u, err := url.Parse(base)
	if err != nil {
		return err
	}
	joined, err := url.JoinPath(u.Path, path)
	if err != nil {
		return err
	}
	u.Path = joined
	if params != nil {
		u.RawQuery = params.Encode()
	}

	logRequest(http.MethodGet, u.String())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	token := c.AccessToken
	if token == "" && c.TokenSource != nil {
		token, err = c.TokenSource.GetAccessToken(ctx)
		if err != nil {
			return err
		}
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	client := c.HTTPClient
	if client == nil {
		client = defaultHTTPClient
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return newAPIError(resp, req, body)
	}

	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		return err
	}

	return nil
}
