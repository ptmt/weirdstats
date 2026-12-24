package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"weirdstats/internal/gps"
	"weirdstats/internal/stats"
)

type Store struct {
	db *sql.DB
}

type Activity struct {
	ID                 int64
	UserID             int64
	Type               string
	Name               string
	StartTime          time.Time
	Description        string
	Distance           float64
	MovingTime         int
	ElevationGain      float64
	AveragePower       float64
	DeviceWatts        *bool
	PowerSourceChecked bool
	AthleteCount       int
	AverageHeartRate   float64
	Visibility         string
	IsPrivate          bool
	HideFromHome       bool
	HiddenByRule       bool
	PhotoURL           string
	UpdatedAt          time.Time
	StreamsFetched     bool
}

type WebhookEvent struct {
	ID         int64
	ObjectID   int64
	ObjectType string
	AspectType string
	OwnerID    int64
	RawPayload string
	ReceivedAt time.Time
}

type Job struct {
	ID          int64
	UserID      int64
	ActivityID  int64
	ParentID    int64
	ErrorCode   string
	Type        string
	Status      string
	Payload     string
	Cursor      string
	Attempts    int
	MaxAttempts int
	LastError   string
	NextRunAt   time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type StravaToken struct {
	UserID       int64
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	UpdatedAt    time.Time
	AthleteID    int64
	AthleteName  string
	Scopes       string
	ConnectionID string
}

type HideRule struct {
	ID        int64
	UserID    int64
	Name      string
	Condition string
	Enabled   bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

type UserFactPreference struct {
	UserID       int64
	FactID       string
	Enabled      bool
	PostToStrava bool
	UpdatedAt    time.Time
}

type ActivityFactMetric struct {
	FactID      string
	MetricID    string
	MetricValue float64
	Summary     string
	UpdatedAt   time.Time
}

type UserYearFactRecord struct {
	ActivityID int64
	UserID     int64
	Year       int
	FactID     string
	MetricID   string
	Value      float64
	Summary    string
	UpdatedAt  time.Time
}

type UserFactMetricHistory struct {
	FactID           string
	MetricID         string
	AllTimeSeenCount int
	AllTimeBestValue float64
	YearSeenCount    int
	YearBestValue    float64
}

type ActivityWithStats struct {
	ProcessingStatus string
	GPSStatus        string
	Activity
	StopCount             int
	StopTotalSeconds      int
	TrafficLightStopCount int
	RoadCrossingCount     int
	HasStats              bool
}

type ActivityStop struct {
	Seq             int
	Lat             float64
	Lon             float64
	StartSeconds    float64
	DurationSeconds int
	HasTrafficLight bool
	HasRoadCrossing bool
	CrossingRoad    string
}

type ActivityTime struct {
	StartTime     time.Time
	MovingTime    int
	EffortScore   float64
	EffortVersion int
}

type ActivityRoutePoint struct {
	Lat float64
	Lon float64
}

func Open(path string) (*Store, error) {
	dsn, err := applySQLiteDefaults(path)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return &Store{db: db}, nil
}

func applySQLiteDefaults(path string) (string, error) {
	if path == "" {
		return path, nil
	}
	base, query, _ := strings.Cut(path, "?")
	values := url.Values{}
	if query != "" {
		parsed, err := url.ParseQuery(query)
		if err != nil {
			return "", err
		}
		values = parsed
	}

	if !hasPragma(values, "busy_timeout") {
		values.Add("_pragma", "busy_timeout(5000)")
	}
	if !isMemoryDSN(base, values) && !hasPragma(values, "journal_mode") {
		values.Add("_pragma", "journal_mode(WAL)")
	}

	if len(values) == 0 {
		return base, nil
	}
	return base + "?" + values.Encode(), nil
}

func hasPragma(values url.Values, name string) bool {
	target := strings.ToLower(name)
	for _, value := range values["_pragma"] {
		normalized := strings.ToLower(strings.TrimSpace(value))
		if strings.HasPrefix(normalized, target) {
			return true
		}
	}
	return false
}

func isMemoryDSN(base string, values url.Values) bool {
	if base == ":memory:" {
		return true
	}
	if strings.HasPrefix(base, "file:") && strings.Contains(strings.ToLower(base), ":memory:") {
		return true
	}
	for _, mode := range values["mode"] {
		if strings.EqualFold(strings.TrimSpace(mode), "memory") {
			return true
		}
	}
	return false
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) InitSchema(ctx context.Context) error {
	// Run migrations for existing databases
	migrations := []string{
		`ALTER TABLE strava_tokens ADD COLUMN athlete_id INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE strava_tokens ADD COLUMN athlete_name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE activities ADD COLUMN distance REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN moving_time INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN elevation_gain REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN average_power REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN device_watts INTEGER`,
		`ALTER TABLE activities ADD COLUMN power_source_checked INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN athlete_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN average_heartrate REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN visibility TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE activities ADD COLUMN is_private INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN hide_from_home INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN hidden_by_rule INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE activity_stats ADD COLUMN effort_score REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE activity_stats ADD COLUMN effort_version INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE activity_stats ADD COLUMN road_crossing_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE activities ADD COLUMN photo_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE user_fact_preferences ADD COLUMN post_to_strava INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE activity_points ADD COLUMN power REAL`,
		`ALTER TABLE activity_points ADD COLUMN grade REAL`,
		`ALTER TABLE activity_points ADD COLUMN heartrate REAL`,
	}
	for _, m := range migrations {
		_, _ = s.db.ExecContext(ctx, m) // ignore errors (column already exists)
	}

	schema := `
CREATE TABLE IF NOT EXISTS activities (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL,
	type TEXT NOT NULL,
	name TEXT NOT NULL,
	start_time INTEGER NOT NULL,
	description TEXT NOT NULL,
	distance REAL NOT NULL DEFAULT 0,
	moving_time INTEGER NOT NULL DEFAULT 0,
	elevation_gain REAL NOT NULL DEFAULT 0,
	average_power REAL NOT NULL DEFAULT 0,
	device_watts INTEGER,
	power_source_checked INTEGER NOT NULL DEFAULT 0,
	athlete_count INTEGER NOT NULL DEFAULT 0,
	average_heartrate REAL NOT NULL DEFAULT 0,
	visibility TEXT NOT NULL DEFAULT '',
	is_private INTEGER NOT NULL DEFAULT 0,
	hide_from_home INTEGER NOT NULL DEFAULT 0,
	hidden_by_rule INTEGER NOT NULL DEFAULT 0,
	photo_url TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS activity_points (
	activity_id INTEGER NOT NULL,
	seq INTEGER NOT NULL,
	lat REAL NOT NULL,
	lon REAL NOT NULL,
	ts INTEGER NOT NULL,
	speed REAL NOT NULL,
	power REAL,
	grade REAL,
	heartrate REAL,
	PRIMARY KEY (activity_id, seq)
);
CREATE TABLE IF NOT EXISTS activity_stats (
	activity_id INTEGER PRIMARY KEY,
	stop_count INTEGER NOT NULL,
	stop_total_seconds INTEGER NOT NULL,
	traffic_light_stop_count INTEGER NOT NULL,
	road_crossing_count INTEGER NOT NULL DEFAULT 0,
	effort_score REAL NOT NULL DEFAULT 0,
	effort_version INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS activity_stops (
	activity_id INTEGER NOT NULL,
	seq INTEGER NOT NULL,
	lat REAL NOT NULL,
	lon REAL NOT NULL,
	start_seconds REAL NOT NULL,
	duration_seconds INTEGER NOT NULL,
	has_traffic_light INTEGER NOT NULL,
	has_road_crossing INTEGER NOT NULL,
	crossing_road TEXT NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (activity_id, seq)
);
CREATE TABLE IF NOT EXISTS activity_detected_facts (
	activity_id INTEGER PRIMARY KEY,
	detected_facts_json TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS activity_fact_metrics (
	activity_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	year INTEGER NOT NULL,
	fact_id TEXT NOT NULL,
	metric_id TEXT NOT NULL,
	metric_value REAL NOT NULL,
	summary TEXT NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (activity_id, fact_id, metric_id)
);
CREATE INDEX IF NOT EXISTS idx_activity_fact_metrics_user_year
	ON activity_fact_metrics (user_id, year, fact_id, metric_id, metric_value DESC, activity_id DESC);
CREATE INDEX IF NOT EXISTS idx_activity_fact_metrics_user_fact_metric
	ON activity_fact_metrics (user_id, fact_id, metric_id, activity_id, metric_value DESC);
CREATE TABLE IF NOT EXISTS activity_queue (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	activity_id INTEGER NOT NULL,
	enqueued_at INTEGER NOT NULL,
	processed_at INTEGER
);
CREATE TABLE IF NOT EXISTS jobs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	type TEXT NOT NULL,
	status TEXT NOT NULL,
	payload TEXT NOT NULL,
	cursor TEXT NOT NULL,
	attempts INTEGER NOT NULL,
	max_attempts INTEGER NOT NULL,
	last_error TEXT NOT NULL,
	next_run_at INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS webhook_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	object_id INTEGER NOT NULL,
	object_type TEXT NOT NULL,
	aspect_type TEXT NOT NULL,
	owner_id INTEGER NOT NULL,
	raw_payload TEXT NOT NULL,
	received_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS strava_tokens (
	user_id INTEGER PRIMARY KEY,
	access_token TEXT NOT NULL,
	refresh_token TEXT NOT NULL,
	expires_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	athlete_id INTEGER NOT NULL DEFAULT 0,
	athlete_name TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS hide_rules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	condition TEXT NOT NULL,
	enabled INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS user_fact_preferences (
	user_id INTEGER NOT NULL,
	fact_id TEXT NOT NULL,
	enabled INTEGER NOT NULL,
	post_to_strava INTEGER NOT NULL DEFAULT 1,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, fact_id)
);
`
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return err
	}
	// Legacy queue is no longer used; clear it to avoid stale backlog.
	_, _ = s.db.ExecContext(ctx, `DELETE FROM activity_queue`)
	return s.initSyncSchema(ctx)
}

func (s *Store) InsertActivity(ctx context.Context, activity Activity, points []gps.Point) (int64, error) {
	if activity.StartTime.IsZero() {
		return 0, errors.New("activity start time required")
	}
	if activity.Type == "" {
		return 0, errors.New("activity type required")
	}
	if activity.Name == "" {
		return 0, errors.New("activity name required")
	}

	return s.upsertActivityWithPoints(ctx, activity, points, false)
}

func (s *Store) UpsertActivity(ctx context.Context, activity Activity, points []gps.Point) (int64, error) {
	if activity.StartTime.IsZero() {
		return 0, errors.New("activity start time required")
	}
	if activity.Type == "" {
		return 0, errors.New("activity type required")
	}
	if activity.Name == "" {
		return 0, errors.New("activity name required")
	}

	return s.upsertActivityWithPoints(ctx, activity, points, true)
}

// UpdateActivityElevations fills in climb for activities already stored, keyed by
// activity ID. IDs the user does not have are ignored.
func (s *Store) UpdateActivityElevations(ctx context.Context, userID int64, gains map[int64]float64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for id, gain := range gains {
		if _, err := tx.ExecContext(ctx, `UPDATE activities SET elevation_gain=? WHERE id=? AND user_id=? AND elevation_gain<>?`, gain, id, userID, gain); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpdateActivityPowerSource(ctx context.Context, userID, activityID int64, deviceWatts *bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := validateActivityWrite(ctx, tx, userID, activityID); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE activities SET device_watts=?, power_source_checked=1, updated_at=? WHERE id=? AND user_id=?`,
		deviceWatts, time.Now().Unix(), activityID, userID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (s *Store) upsertActivityWithPoints(ctx context.Context, activity Activity, points []gps.Point, allowUpsert bool) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if err := validateActivityWrite(ctx, tx, activity.UserID, activity.ID); err != nil {
		return 0, err
	}
	var res sql.Result
	if allowUpsert && activity.ID != 0 {
		res, err = tx.ExecContext(ctx, `
INSERT INTO activities (id, user_id, type, name, start_time, description, distance, moving_time, elevation_gain, average_power, device_watts, power_source_checked, athlete_count, average_heartrate, visibility, is_private, hide_from_home, photo_url, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	user_id = excluded.user_id,
	type = excluded.type,
	name = excluded.name,
	start_time = excluded.start_time,
	description = excluded.description,
	distance = excluded.distance,
	moving_time = excluded.moving_time,
	elevation_gain = excluded.elevation_gain,
	average_power = excluded.average_power,
	device_watts = excluded.device_watts,
	power_source_checked = excluded.power_source_checked,
	athlete_count = excluded.athlete_count,
	average_heartrate = excluded.average_heartrate,
	visibility = excluded.visibility,
	is_private = excluded.is_private,
	hide_from_home = excluded.hide_from_home,
	photo_url = excluded.photo_url,
	updated_at = excluded.updated_at
`, activity.ID, activity.UserID, activity.Type, activity.Name, activity.StartTime.Unix(), activity.Description, activity.Distance, activity.MovingTime, activity.ElevationGain, activity.AveragePower, activity.DeviceWatts, boolToInt(activity.PowerSourceChecked), activity.AthleteCount, activity.AverageHeartRate, activity.Visibility, boolToInt(activity.IsPrivate), boolToInt(activity.HideFromHome), activity.PhotoURL, time.Now().Unix())
	} else if activity.ID != 0 {
		res, err = tx.ExecContext(ctx, `
INSERT INTO activities (id, user_id, type, name, start_time, description, distance, moving_time, elevation_gain, average_power, device_watts, power_source_checked, athlete_count, average_heartrate, visibility, is_private, hide_from_home, photo_url, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`, activity.ID, activity.UserID, activity.Type, activity.Name, activity.StartTime.Unix(), activity.Description, activity.Distance, activity.MovingTime, activity.ElevationGain, activity.AveragePower, activity.DeviceWatts, boolToInt(activity.PowerSourceChecked), activity.AthleteCount, activity.AverageHeartRate, activity.Visibility, boolToInt(activity.IsPrivate), boolToInt(activity.HideFromHome), activity.PhotoURL, time.Now().Unix())
	} else {
		res, err = tx.ExecContext(ctx, `
INSERT INTO activities (user_id, type, name, start_time, description, distance, moving_time, elevation_gain, average_power, device_watts, power_source_checked, athlete_count, average_heartrate, visibility, is_private, hide_from_home, photo_url, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`, activity.UserID, activity.Type, activity.Name, activity.StartTime.Unix(), activity.Description, activity.Distance, activity.MovingTime, activity.ElevationGain, activity.AveragePower, activity.DeviceWatts, boolToInt(activity.PowerSourceChecked), activity.AthleteCount, activity.AverageHeartRate, activity.Visibility, boolToInt(activity.IsPrivate), boolToInt(activity.HideFromHome), activity.PhotoURL, time.Now().Unix())
	}
	if err != nil {
		return 0, err
	}

	activityID := activity.ID
	if activityID == 0 {
		activityID, err = res.LastInsertId()
		if err != nil {
			return 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE activities SET streams_fetched=? WHERE id=?", activity.StreamsFetched, activityID); err != nil {
		return 0, err
	}
	if allowUpsert {
		if _, err := tx.ExecContext(ctx, `
DELETE FROM activity_points
WHERE activity_id = ?
`, activityID); err != nil {
			return 0, err
		}
	}

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO activity_points (activity_id, seq, lat, lon, ts, speed, power, grade, heartrate)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for i, p := range points {
		var power any
		if p.HasPower {
			power = p.Power
		}
		var grade any
		if p.HasGrade {
			grade = p.Grade
		}
		var heartrate any
		if p.HasHeartRate {
			heartrate = p.HeartRate
		}
		_, err = stmt.ExecContext(ctx, activityID, i, p.Lat, p.Lon, p.Time.Unix(), p.Speed, power, grade, heartrate)
		if err != nil {
			return 0, err
		}
	}

	preview := make([]ActivityRoutePoint, 0, len(points))
	for _, point := range points {
		preview = append(preview, ActivityRoutePoint{Lat: point.Lat, Lon: point.Lon})
	}
	previewJSON, err := json.Marshal(sampleActivityRoutePoints(preview, 48))
	if err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO activity_route_previews(activity_id,points) VALUES(?,?)
ON CONFLICT(activity_id) DO UPDATE SET points=excluded.points`, activityID, string(previewJSON)); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}

	return activityID, nil
}

func (s *Store) EnqueueActivity(ctx context.Context, activityID, userID int64) error {
	if activityID == 0 {
		return errors.New("activity id required")
	}
	payload, err := json.Marshal(struct {
		ActivityID int64 `json:"activity_id"`
		UserID     int64 `json:"user_id,omitempty"`
	}{ActivityID: activityID, UserID: userID})
	if err != nil {
		return err
	}
	_, err = s.CreateJob(ctx, Job{
		UserID:      userID,
		ActivityID:  activityID,
		Type:        "process_activity",
		Payload:     string(payload),
		Cursor:      "{}",
		MaxAttempts: 10,
		NextRunAt:   time.Now(),
	})
	return err
}

func (s *Store) HasActivity(ctx context.Context, activityID int64) (bool, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT 1
FROM activities
WHERE id = ?
`, activityID)
	var marker int
	if err := row.Scan(&marker); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *Store) CountActivityPoints(ctx context.Context, activityID int64) (int, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM activity_points
WHERE activity_id = ?
`, activityID)
	var count int
	if err := row.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) CountQueue(ctx context.Context) (int, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM jobs
WHERE type = 'process_activity'
	AND status IN ('queued', 'retry', 'running', 'waiting')
`)
	var count int
	if err := row.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM strava_tokens
`)
	var count int
	if err := row.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) ListActivityTimes(ctx context.Context, userID int64, start, end time.Time) ([]ActivityTime, error) {
	if userID == 0 {
		userID = 1
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT a.start_time,
	a.moving_time,
	COALESCE(s.effort_score, 0),
	COALESCE(s.effort_version, 0)
FROM activities a
LEFT JOIN activity_stats s ON s.activity_id = a.id
WHERE a.user_id = ?
	AND a.start_time >= ?
	AND a.start_time < ?
ORDER BY a.start_time
`, userID, start.Unix(), end.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var activities []ActivityTime
	for rows.Next() {
		var item ActivityTime
		var startTime int64
		if err := rows.Scan(&startTime, &item.MovingTime, &item.EffortScore, &item.EffortVersion); err != nil {
			return nil, err
		}
		item.StartTime = time.Unix(startTime, 0)
		activities = append(activities, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return activities, nil
}

func (s *Store) ListRecentAverageHeartrates(ctx context.Context, userID int64, before time.Time, limit int) ([]float64, error) {
	if userID == 0 {
		userID = 1
	}
	if limit <= 0 {
		return nil, nil
	}
	if before.IsZero() {
		before = time.Now()
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT average_heartrate
FROM activities
WHERE user_id = ? AND average_heartrate > 0 AND start_time < ?
ORDER BY start_time DESC
LIMIT ?
`, userID, before.Unix(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var values []float64
	for rows.Next() {
		var hr float64
		if err := rows.Scan(&hr); err != nil {
			return nil, err
		}
		values = append(values, hr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func (s *Store) ListActivityYears(ctx context.Context, userID int64) ([]int, error) {
	if userID == 0 {
		userID = 1
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT DISTINCT strftime('%Y', start_time, 'unixepoch') AS year
FROM activities
WHERE user_id = ?
ORDER BY year DESC
`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var years []int
	for rows.Next() {
		var yearStr string
		if err := rows.Scan(&yearStr); err != nil {
			return nil, err
		}
		year, err := strconv.Atoi(yearStr)
		if err != nil {
			return nil, err
		}
		years = append(years, year)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return years, nil
}

func (s *Store) ListJobs(ctx context.Context, limit int) ([]Job, error) {
	if limit <= 0 {
		limit = 20
	}
	return s.listJobs(ctx, `
SELECT id, type, status, payload, cursor, attempts, max_attempts, last_error, next_run_at, created_at, updated_at, user_id, activity_id, parent_id, error_code
FROM jobs
ORDER BY updated_at DESC, id DESC
LIMIT ?
`, limit)
}

func (s *Store) ListJobsByType(ctx context.Context, jobType string, limit int) ([]Job, error) {
	if jobType == "" {
		return nil, errors.New("job type required")
	}
	if limit <= 0 {
		limit = 20
	}
	return s.listJobs(ctx, `
SELECT id, type, status, payload, cursor, attempts, max_attempts, last_error, next_run_at, created_at, updated_at, user_id, activity_id, parent_id, error_code
FROM jobs
WHERE type = ?
ORDER BY updated_at DESC, id DESC
LIMIT ?
`, jobType, limit)
}

func (s *Store) ListJobsExcludingType(ctx context.Context, jobType string, limit int) ([]Job, error) {
	if jobType == "" {
		return nil, errors.New("job type required")
	}
	if limit <= 0 {
		limit = 20
	}
	return s.listJobs(ctx, `
SELECT id, type, status, payload, cursor, attempts, max_attempts, last_error, next_run_at, created_at, updated_at, user_id, activity_id, parent_id, error_code
FROM jobs
WHERE type != ?
ORDER BY updated_at DESC, id DESC
LIMIT ?
`, jobType, limit)
}

func (s *Store) listJobs(ctx context.Context, query string, args ...interface{}) ([]Job, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []Job
	for rows.Next() {
		var job Job
		var nextRunAt int64
		var createdAt int64
		var updatedAt int64
		if err := rows.Scan(&job.ID, &job.Type, &job.Status, &job.Payload, &job.Cursor, &job.Attempts, &job.MaxAttempts, &job.LastError,
			&nextRunAt, &createdAt, &updatedAt, &job.UserID, &job.ActivityID, &job.ParentID, &job.ErrorCode); err != nil {
			return nil, err
		}
		job.NextRunAt = time.Unix(nextRunAt, 0)
		job.CreatedAt = time.Unix(createdAt, 0)
		job.UpdatedAt = time.Unix(updatedAt, 0)
		jobs = append(jobs, job)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return jobs, nil
}

func (s *Store) DeleteJobs(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM jobs`)
	return err
}

type jobDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Store) CreateJob(ctx context.Context, job Job) (int64, error) {
	return createJob(ctx, s.db, job)
}
func createJob(ctx context.Context, db jobDB, job Job) (int64, error) {
	if job.Type == "" {
		return 0, errors.New("job type required")
	}
	if job.Status == "" {
		job.Status = "queued"
	}
	if job.Payload == "" {
		job.Payload = "{}"
	}
	if job.Cursor == "" {
		job.Cursor = "{}"
	}
	if job.MaxAttempts <= 0 {
		job.MaxAttempts = 10
	}
	if job.NextRunAt.IsZero() {
		job.NextRunAt = time.Now()
	}
	now := time.Now()
	if job.CreatedAt.IsZero() {
		job.CreatedAt = now
	}
	if job.UpdatedAt.IsZero() {
		job.UpdatedAt = now
	}
	var owner struct {
		UserID     int64 `json:"user_id"`
		ActivityID int64 `json:"activity_id"`
	}
	_ = json.Unmarshal([]byte(job.Payload), &owner)
	if job.UserID == 0 {
		job.UserID = owner.UserID
	}
	if job.ActivityID == 0 {
		job.ActivityID = owner.ActivityID
	}
	if job.UserID == 0 && job.ActivityID != 0 {
		_ = db.QueryRowContext(ctx, "SELECT user_id FROM activities WHERE id=?", job.ActivityID).Scan(&job.UserID)
	}
	claimID, _ := ctx.Value(jobContextKey{}).(int64)
	res, err := db.ExecContext(ctx, `
INSERT INTO jobs (type,status,payload,cursor,attempts,max_attempts,last_error,next_run_at,created_at,updated_at,user_id,activity_id,parent_id,error_code)
SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,? WHERE (?=0 OR EXISTS(SELECT 1 FROM jobs WHERE id=?)) AND NOT EXISTS (
 SELECT 1 FROM jobs WHERE user_id=? AND activity_id=? AND type=? AND status IN ('queued','running','retry','waiting','blocked') AND (?!=0 OR payload=?)
)
`, job.Type, job.Status, job.Payload, job.Cursor, job.Attempts, job.MaxAttempts, job.LastError,
		job.NextRunAt.Unix(), job.CreatedAt.Unix(), job.UpdatedAt.Unix(), job.UserID, job.ActivityID, job.ParentID, job.ErrorCode,
		claimID, claimID, job.UserID, job.ActivityID, job.Type, job.ActivityID, job.Payload)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if n == 0 {
		var id int64
		err := db.QueryRowContext(ctx, "SELECT id FROM jobs WHERE user_id=? AND activity_id=? AND type=? AND status IN ('queued','running','retry','waiting','blocked') AND (?!=0 OR payload=?) ORDER BY id LIMIT 1", job.UserID, job.ActivityID, job.Type, job.ActivityID, job.Payload).Scan(&id)
		return id, err
	}
	return res.LastInsertId()
}

func (s *Store) ClaimJob(ctx context.Context, now time.Time, staleAfter time.Duration) (Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	staleCutoff := now.Add(-staleAfter).Unix()
	row := tx.QueryRowContext(ctx, `
SELECT id, type, status, payload, cursor, attempts, max_attempts, last_error, next_run_at, created_at, updated_at, user_id, activity_id, parent_id, error_code
FROM jobs
WHERE (
	(status IN ('queued', 'retry', 'waiting') AND next_run_at <= ?)
	OR (status = 'running' AND updated_at <= ?)
)
AND (type='enrich_activity' OR NOT EXISTS(SELECT 1 FROM api_cooldowns WHERE provider='strava' AND until_unix>?))
AND (type='enrich_activity' OR (parent_id=0 AND type!='sync_activities_since') OR NOT EXISTS(SELECT 1 FROM api_cooldowns WHERE provider='strava_backfill' AND until_unix>?))
AND (type!='enrich_activity' OR NOT EXISTS(SELECT 1 FROM api_cooldowns WHERE provider='overpass' AND until_unix>?))
ORDER BY CASE WHEN type IN ('sync_latest','apply_activity_rules') THEN 0 ELSE 1 END,
 COALESCE((SELECT sequence FROM job_dispatch WHERE user_id=jobs.user_id),0), next_run_at, id
LIMIT 1
`, now.Unix(), staleCutoff, now.Unix(), now.Unix(), now.Unix())

	var job Job
	var nextRunAt int64
	var createdAt int64
	var updatedAt int64
	if err = row.Scan(&job.ID, &job.Type, &job.Status, &job.Payload, &job.Cursor, &job.Attempts, &job.MaxAttempts, &job.LastError,
		&nextRunAt, &createdAt, &updatedAt, &job.UserID, &job.ActivityID, &job.ParentID, &job.ErrorCode); err != nil {
		_ = tx.Rollback()
		return Job{}, err
	}
	job.NextRunAt = time.Unix(nextRunAt, 0)
	job.CreatedAt = time.Unix(createdAt, 0)
	job.UpdatedAt = time.Unix(updatedAt, 0)

	if _, err = tx.ExecContext(ctx, `INSERT INTO job_dispatch(user_id,sequence) VALUES(?,(SELECT COALESCE(MAX(sequence),0)+1 FROM job_dispatch))
ON CONFLICT(user_id) DO UPDATE SET sequence=excluded.sequence`, job.UserID); err != nil {
		return Job{}, err
	}
	job.Status = "running"
	job.UpdatedAt = now
	if _, err = tx.ExecContext(ctx, `
UPDATE jobs
SET status = ?, updated_at = ?
WHERE id = ?
`, job.Status, job.UpdatedAt.Unix(), job.ID); err != nil {
		_ = tx.Rollback()
		return Job{}, err
	}

	if err = tx.Commit(); err != nil {
		return Job{}, err
	}
	return job, nil
}

func (s *Store) MarkJobQueued(ctx context.Context, jobID int64, cursor string, nextRunAt time.Time) error {
	if nextRunAt.IsZero() {
		nextRunAt = time.Now()
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE jobs
SET status = 'queued',
	cursor = ?,
	last_error = '',
	next_run_at = ?,
	updated_at = ?
WHERE id = ?
`, cursor, nextRunAt.Unix(), time.Now().Unix(), jobID)
	return err
}

func (s *Store) MarkJobRetry(ctx context.Context, jobID int64, cursor string, lastError string, nextRunAt time.Time) error {
	if nextRunAt.IsZero() {
		nextRunAt = time.Now()
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE jobs
SET status = 'retry',
	cursor = ?,
		last_error = ?,
	next_run_at = ?,
	updated_at = ?,
	attempts = attempts + 1
WHERE id = ?
`, cursor, lastError, nextRunAt.Unix(), time.Now().Unix(), jobID)
	return err
}

func (s *Store) MarkJobFailed(ctx context.Context, jobID int64, cursor string, lastError string) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE jobs
SET status = 'failed',
	cursor = ?,
	last_error = ?,
	updated_at = ?
WHERE id = ?
`, cursor, lastError, time.Now().Unix(), jobID)
	return err
}

func (s *Store) MarkJobCompleted(ctx context.Context, jobID int64, cursor string) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE jobs
SET status = 'completed',
	cursor = ?,
	last_error = '',
	updated_at = ?
WHERE id = ?
`, cursor, time.Now().Unix(), jobID)
	return err
}

func (s *Store) InsertWebhookEvent(ctx context.Context, event WebhookEvent) (int64, error) {
	if event.ReceivedAt.IsZero() {
		event.ReceivedAt = time.Now()
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO webhook_events (object_id, object_type, aspect_type, owner_id, raw_payload, received_at)
VALUES (?, ?, ?, ?, ?, ?)
`, event.ObjectID, event.ObjectType, event.AspectType, event.OwnerID, event.RawPayload, event.ReceivedAt.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) CountWebhookEvents(ctx context.Context) (int, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM webhook_events
`)
	var count int
	if err := row.Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

func (s *Store) UpsertStravaToken(ctx context.Context, token StravaToken) error {
	return upsertStravaToken(ctx, s.db, token)
}
func upsertStravaToken(ctx context.Context, db jobDB, token StravaToken) error {
	if token.UserID == 0 {
		token.UserID = 1
	}
	if token.UpdatedAt.IsZero() {
		token.UpdatedAt = time.Now()
	}
	if token.ExpiresAt.IsZero() {
		token.ExpiresAt = time.Now().Add(-time.Minute)
	}

	_, err := db.ExecContext(ctx, `
INSERT INTO strava_tokens (user_id, access_token, refresh_token, expires_at, updated_at, athlete_id, athlete_name, scopes, connection_id)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(user_id) DO UPDATE SET
	access_token = excluded.access_token,
	refresh_token = excluded.refresh_token,
	expires_at = excluded.expires_at,
	updated_at = excluded.updated_at,
	athlete_id = CASE WHEN excluded.athlete_id != 0 THEN excluded.athlete_id ELSE strava_tokens.athlete_id END,
	athlete_name = CASE WHEN excluded.athlete_name != '' THEN excluded.athlete_name ELSE strava_tokens.athlete_name END,
	scopes = CASE WHEN excluded.scopes != '' THEN excluded.scopes ELSE strava_tokens.scopes END,
	connection_id = CASE WHEN excluded.connection_id != '' THEN excluded.connection_id ELSE strava_tokens.connection_id END
`, token.UserID, token.AccessToken, token.RefreshToken, token.ExpiresAt.Unix(), token.UpdatedAt.Unix(), token.AthleteID, token.AthleteName, token.Scopes, token.ConnectionID)
	return err
}

func (s *Store) GetStravaToken(ctx context.Context, userID int64) (StravaToken, error) {
	if userID == 0 {
		userID = 1
	}
	row := s.db.QueryRowContext(ctx, `
SELECT access_token, refresh_token, expires_at, updated_at, athlete_id, athlete_name, scopes, connection_id
FROM strava_tokens
WHERE user_id = ?
`, userID)
	var token StravaToken
	token.UserID = userID
	var expiresAt int64
	var updatedAt int64
	if err := row.Scan(&token.AccessToken, &token.RefreshToken, &expiresAt, &updatedAt, &token.AthleteID, &token.AthleteName, &token.Scopes, &token.ConnectionID); err != nil {
		return StravaToken{}, err
	}
	token.ExpiresAt = time.Unix(expiresAt, 0)
	token.UpdatedAt = time.Unix(updatedAt, 0)
	return token, nil
}

func (s *Store) GetStravaTokenByAthleteID(ctx context.Context, athleteID int64) (StravaToken, error) {
	if athleteID == 0 {
		return StravaToken{}, errors.New("athlete id required")
	}
	row := s.db.QueryRowContext(ctx, `
SELECT user_id, access_token, refresh_token, expires_at, updated_at, athlete_id, athlete_name, scopes, connection_id
FROM strava_tokens
WHERE athlete_id = ?
`, athleteID)
	var token StravaToken
	var expiresAt int64
	var updatedAt int64
	if err := row.Scan(&token.UserID, &token.AccessToken, &token.RefreshToken, &expiresAt, &updatedAt, &token.AthleteID, &token.AthleteName, &token.Scopes, &token.ConnectionID); err != nil {
		return StravaToken{}, err
	}
	token.ExpiresAt = time.Unix(expiresAt, 0)
	token.UpdatedAt = time.Unix(updatedAt, 0)
	return token, nil
}

func (s *Store) DeleteStravaToken(ctx context.Context, userID int64) error {
	if userID == 0 {
		return errors.New("user id required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "DELETE FROM jobs WHERE user_id=?", userID); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM strava_tokens WHERE user_id=?", userID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListHideRules(ctx context.Context, userID int64) ([]HideRule, error) {
	if userID == 0 {
		userID = 1
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, user_id, name, condition, enabled, created_at, updated_at
FROM hide_rules
WHERE user_id = ?
ORDER BY created_at DESC
`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rules []HideRule
	for rows.Next() {
		var rule HideRule
		var enabled int
		var createdAt int64
		var updatedAt int64
		if err := rows.Scan(
			&rule.ID,
			&rule.UserID,
			&rule.Name,
			&rule.Condition,
			&enabled,
			&createdAt,
			&updatedAt,
		); err != nil {
			return nil, err
		}
		rule.Enabled = enabled != 0
		rule.CreatedAt = time.Unix(createdAt, 0)
		rule.UpdatedAt = time.Unix(updatedAt, 0)
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rules, nil
}

func (s *Store) CreateHideRule(ctx context.Context, rule HideRule) (int64, error) {
	if rule.UserID == 0 {
		rule.UserID = 1
	}
	now := time.Now()
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = now
	}
	if rule.UpdatedAt.IsZero() {
		rule.UpdatedAt = now
	}
	res, err := s.db.ExecContext(ctx, `
INSERT INTO hide_rules (user_id, name, condition, enabled, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
`, rule.UserID, rule.Name, rule.Condition, boolToInt(rule.Enabled), rule.CreatedAt.Unix(), rule.UpdatedAt.Unix())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateHideRuleEnabled(ctx context.Context, ruleID int64, enabled bool) error {
	if ruleID == 0 {
		return errors.New("rule id required")
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE hide_rules
SET enabled = ?, updated_at = ?
WHERE id = ?
`, boolToInt(enabled), time.Now().Unix(), ruleID)
	return err
}

func (s *Store) UpdateHideRuleEnabledForUser(ctx context.Context, userID, ruleID int64, enabled bool) error {
	if userID == 0 {
		return errors.New("user id required")
	}
	if ruleID == 0 {
		return errors.New("rule id required")
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE hide_rules
SET enabled = ?, updated_at = ?
WHERE id = ? AND user_id = ?
`, boolToInt(enabled), time.Now().Unix(), ruleID, userID)
	return err
}

func (s *Store) UpdateHideRuleForUser(ctx context.Context, userID, ruleID int64, name, condition string) error {
	if userID == 0 {
		return errors.New("user id required")
	}
	if ruleID <= 0 {
		return errors.New("rule id required")
	}
	res, err := s.db.ExecContext(ctx, `
UPDATE hide_rules
SET name = ?, condition = ?, updated_at = ?
WHERE id = ? AND user_id = ?
`, name, condition, time.Now().Unix(), ruleID, userID)
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) DeleteHideRule(ctx context.Context, ruleID int64) error {
	if ruleID == 0 {
		return errors.New("rule id required")
	}
	_, err := s.db.ExecContext(ctx, `
DELETE FROM hide_rules
WHERE id = ?
`, ruleID)
	return err
}

func (s *Store) DeleteHideRuleForUser(ctx context.Context, userID, ruleID int64) error {
	if userID == 0 {
		return errors.New("user id required")
	}
	if ruleID == 0 {
		return errors.New("rule id required")
	}
	_, err := s.db.ExecContext(ctx, `
DELETE FROM hide_rules
WHERE id = ? AND user_id = ?
	`, ruleID, userID)
	return err
}

func (s *Store) ListUserFactPreferences(ctx context.Context, userID int64) ([]UserFactPreference, error) {
	if userID == 0 {
		userID = 1
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT user_id, fact_id, enabled, post_to_strava, updated_at
FROM user_fact_preferences
WHERE user_id = ?
ORDER BY fact_id
`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var prefs []UserFactPreference
	for rows.Next() {
		var pref UserFactPreference
		var enabled int
		var postToStrava int
		var updatedAt int64
		if err := rows.Scan(&pref.UserID, &pref.FactID, &enabled, &postToStrava, &updatedAt); err != nil {
			return nil, err
		}
		pref.Enabled = enabled != 0
		pref.PostToStrava = postToStrava != 0
		pref.UpdatedAt = time.Unix(updatedAt, 0)
		prefs = append(prefs, pref)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return prefs, nil
}

func (s *Store) ReplaceUserFactPreferences(ctx context.Context, userID int64, prefs []UserFactPreference) error {
	if userID == 0 {
		userID = 1
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if _, err := tx.ExecContext(ctx, `
DELETE FROM user_fact_preferences
WHERE user_id = ?
`, userID); err != nil {
		return err
	}

	if len(prefs) == 0 {
		return tx.Commit()
	}

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO user_fact_preferences (user_id, fact_id, enabled, post_to_strava, updated_at)
VALUES (?, ?, ?, ?, ?)
`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	now := time.Now().Unix()
	for _, pref := range prefs {
		factID := strings.TrimSpace(pref.FactID)
		if factID == "" {
			return errors.New("fact id required")
		}
		if _, err := stmt.ExecContext(ctx, userID, factID, boolToInt(pref.Enabled), boolToInt(pref.PostToStrava), now); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) DeleteUserData(ctx context.Context, userID int64) error {
	if userID == 0 {
		return errors.New("user id required")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = deleteUserData(ctx, tx, userID); err != nil {
		return err
	}
	return tx.Commit()
}
func deleteUserData(ctx context.Context, tx *sql.Tx, userID int64) error {
	for _, query := range []string{
		"DELETE FROM automation_events WHERE user_id=?",
		"DELETE FROM jobs WHERE user_id=?",
		"DELETE FROM activity_tombstones WHERE user_id=?",
		"DELETE FROM processing_preferences WHERE user_id=?",
		"DELETE FROM job_dispatch WHERE user_id=?",
		"DELETE FROM activity_stops WHERE activity_id IN (SELECT id FROM activities WHERE user_id=?)",
		"DELETE FROM activity_route_previews WHERE activity_id IN (SELECT id FROM activities WHERE user_id=?)",
	} {
		if _, err := tx.ExecContext(ctx, query, userID); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `
DELETE FROM activity_points
WHERE activity_id IN (SELECT id FROM activities WHERE user_id = ?)
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM activity_stats
WHERE activity_id IN (SELECT id FROM activities WHERE user_id = ?)
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM activity_detected_facts
WHERE activity_id IN (SELECT id FROM activities WHERE user_id = ?)
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM activity_fact_metrics
WHERE user_id = ?
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM activity_queue
WHERE activity_id IN (SELECT id FROM activities WHERE user_id = ?)
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM activities
WHERE user_id = ?
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM webhook_events
WHERE owner_id = ?
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM strava_tokens
WHERE user_id = ?
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM hide_rules
WHERE user_id = ?
`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
DELETE FROM user_fact_preferences
WHERE user_id = ?
`, userID); err != nil {
		return err
	}

	return nil
}

func (s *Store) ReassignUserData(ctx context.Context, fromUserID, toUserID int64) error {
	if fromUserID == 0 || toUserID == 0 {
		return errors.New("both user ids required")
	}
	if fromUserID == toUserID {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	for _, stmt := range []struct {
		query string
		args  []interface{}
	}{
		{
			query: `UPDATE activities SET user_id = ? WHERE user_id = ?`,
			args:  []interface{}{toUserID, fromUserID},
		},
		{
			query: `UPDATE hide_rules SET user_id = ? WHERE user_id = ?`,
			args:  []interface{}{toUserID, fromUserID},
		},
		{
			query: `UPDATE user_fact_preferences SET user_id = ? WHERE user_id = ?`,
			args:  []interface{}{toUserID, fromUserID},
		},
		{
			query: `UPDATE activity_fact_metrics SET user_id = ? WHERE user_id = ?`,
			args:  []interface{}{toUserID, fromUserID},
		},
		{
			query: `UPDATE webhook_events SET owner_id = ? WHERE owner_id = ?`,
			args:  []interface{}{toUserID, fromUserID},
		},
	} {
		if _, err := tx.ExecContext(ctx, stmt.query, stmt.args...); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (s *Store) DequeueActivity(ctx context.Context) (queueID int64, activityID int64, err error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, activity_id
FROM activity_queue
WHERE processed_at IS NULL
ORDER BY id
LIMIT 1
`)
	if err := row.Scan(&queueID, &activityID); err != nil {
		return 0, 0, err
	}
	return queueID, activityID, nil
}

func (s *Store) MarkProcessed(ctx context.Context, queueID int64) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE activity_queue
SET processed_at = ?
WHERE id = ?
`, time.Now().Unix(), queueID)
	return err
}

func (s *Store) LoadActivityPoints(ctx context.Context, activityID int64) ([]gps.Point, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT lat, lon, ts, speed, power, grade, heartrate
FROM activity_points
WHERE activity_id = ?
ORDER BY seq
`, activityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []gps.Point
	for rows.Next() {
		var p gps.Point
		var ts int64
		var power sql.NullFloat64
		var grade sql.NullFloat64
		var heartrate sql.NullFloat64
		if err := rows.Scan(&p.Lat, &p.Lon, &ts, &p.Speed, &power, &grade, &heartrate); err != nil {
			return nil, err
		}
		p.Time = time.Unix(ts, 0)
		if power.Valid {
			p.Power = power.Float64
			p.HasPower = true
		}
		if grade.Valid {
			p.Grade = grade.Float64
			p.HasGrade = true
		}
		if heartrate.Valid {
			p.HeartRate = heartrate.Float64
			p.HasHeartRate = true
		}
		points = append(points, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return points, nil
}

func (s *Store) LoadActivityStops(ctx context.Context, activityID int64) ([]ActivityStop, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT seq, lat, lon, start_seconds, duration_seconds, has_traffic_light, has_road_crossing, crossing_road
FROM activity_stops
WHERE activity_id = ?
ORDER BY seq
`, activityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stops []ActivityStop
	for rows.Next() {
		var stop ActivityStop
		var hasLight int
		var hasCrossing int
		if err := rows.Scan(
			&stop.Seq,
			&stop.Lat,
			&stop.Lon,
			&stop.StartSeconds,
			&stop.DurationSeconds,
			&hasLight,
			&hasCrossing,
			&stop.CrossingRoad,
		); err != nil {
			return nil, err
		}
		stop.HasTrafficLight = hasLight != 0
		stop.HasRoadCrossing = hasCrossing != 0
		stops = append(stops, stop)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return stops, nil
}

func (s *Store) UpsertActivityDetectedFacts(ctx context.Context, activityID int64, detectedFactsJSON string, updatedAt time.Time) error {
	if activityID == 0 {
		return errors.New("activity id required")
	}
	if detectedFactsJSON == "" {
		detectedFactsJSON = "[]"
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = validateDerivedWrite(ctx, tx, activityID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO activity_detected_facts (activity_id, detected_facts_json, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(activity_id) DO UPDATE SET
	detected_facts_json = excluded.detected_facts_json,
	updated_at = excluded.updated_at
`, activityID, detectedFactsJSON, updatedAt.Unix())
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetActivityDetectedFacts(ctx context.Context, activityID int64) (string, time.Time, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT detected_facts_json, updated_at
FROM activity_detected_facts
WHERE activity_id = ?
`, activityID)
	var detectedFactsJSON string
	var updatedAt int64
	if err := row.Scan(&detectedFactsJSON, &updatedAt); err != nil {
		return "", time.Time{}, err
	}
	return detectedFactsJSON, time.Unix(updatedAt, 0), nil
}

func (s *Store) ReplaceActivityFactMetrics(ctx context.Context, activity Activity, metrics []ActivityFactMetric) error {
	if activity.ID == 0 {
		return errors.New("activity id required")
	}
	userID := activity.UserID
	if userID == 0 {
		userID = 1
	}
	if len(metrics) > 0 && activity.StartTime.IsZero() {
		return errors.New("activity start time required")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if err = validateDerivedWrite(ctx, tx, activity.ID); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
DELETE FROM activity_fact_metrics
WHERE activity_id = ?
`, activity.ID); err != nil {
		return err
	}

	if len(metrics) == 0 {
		return tx.Commit()
	}

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO activity_fact_metrics (activity_id, user_id, year, fact_id, metric_id, metric_value, summary, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	year := activity.StartTime.UTC().Year()
	now := time.Now()
	for _, metric := range metrics {
		factID := strings.TrimSpace(metric.FactID)
		if factID == "" {
			return errors.New("fact id required")
		}
		metricID := strings.TrimSpace(metric.MetricID)
		if metricID == "" {
			return errors.New("metric id required")
		}
		updatedAt := metric.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = now
		}
		if _, err := stmt.ExecContext(
			ctx,
			activity.ID,
			userID,
			year,
			factID,
			metricID,
			metric.MetricValue,
			metric.Summary,
			updatedAt.Unix(),
		); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ListActivityFactMetrics(ctx context.Context, activityID int64) ([]ActivityFactMetric, error) {
	if activityID == 0 {
		return nil, errors.New("activity id required")
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT fact_id, metric_id, metric_value, summary, updated_at
FROM activity_fact_metrics
WHERE activity_id = ?
ORDER BY fact_id, metric_id
`, activityID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var metrics []ActivityFactMetric
	for rows.Next() {
		var metric ActivityFactMetric
		var updatedAt int64
		if err := rows.Scan(&metric.FactID, &metric.MetricID, &metric.MetricValue, &metric.Summary, &updatedAt); err != nil {
			return nil, err
		}
		metric.UpdatedAt = time.Unix(updatedAt, 0)
		metrics = append(metrics, metric)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return metrics, nil
}

func (s *Store) ListUserYearFactRecords(ctx context.Context, userID int64, year int) ([]UserYearFactRecord, error) {
	if userID == 0 {
		userID = 1
	}
	if year == 0 {
		return nil, errors.New("year required")
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT m.activity_id, m.user_id, m.year, m.fact_id, m.metric_id, m.metric_value, m.summary, m.updated_at
FROM activity_fact_metrics m
WHERE m.user_id = ?
	AND m.year = ?
	AND NOT EXISTS (
		SELECT 1
		FROM activity_fact_metrics other
		WHERE other.user_id = m.user_id
			AND other.year = m.year
			AND other.fact_id = m.fact_id
			AND other.metric_id = m.metric_id
			AND (
				other.metric_value > m.metric_value
				OR (other.metric_value = m.metric_value AND other.activity_id > m.activity_id)
			)
	)
ORDER BY m.fact_id, m.metric_id
`, userID, year)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []UserYearFactRecord
	for rows.Next() {
		var record UserYearFactRecord
		var updatedAt int64
		if err := rows.Scan(
			&record.ActivityID,
			&record.UserID,
			&record.Year,
			&record.FactID,
			&record.MetricID,
			&record.Value,
			&record.Summary,
			&updatedAt,
		); err != nil {
			return nil, err
		}
		record.UpdatedAt = time.Unix(updatedAt, 0)
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return records, nil
}

func (s *Store) ListUserFactMetricHistories(ctx context.Context, userID, excludeActivityID int64, year int, metrics []ActivityFactMetric) (map[string]UserFactMetricHistory, error) {
	if userID == 0 {
		userID = 1
	}

	histories := make(map[string]UserFactMetricHistory)
	if len(metrics) == 0 {
		return histories, nil
	}

	type metricKey struct {
		factID   string
		metricID string
	}

	keys := make([]metricKey, 0, len(metrics))
	seen := make(map[string]struct{}, len(metrics))
	for _, metric := range metrics {
		factID := strings.TrimSpace(metric.FactID)
		if factID == "" {
			return nil, errors.New("fact id required")
		}
		metricID := strings.TrimSpace(metric.MetricID)
		if metricID == "" {
			return nil, errors.New("metric id required")
		}
		key := factID + ":" + metricID
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, metricKey{factID: factID, metricID: metricID})
	}
	if len(keys) == 0 {
		return histories, nil
	}

	query := strings.Builder{}
	query.WriteString(`
SELECT
	fact_id,
	metric_id,
	COUNT(*),
	MAX(metric_value),
	SUM(CASE WHEN year = ? THEN 1 ELSE 0 END),
	MAX(CASE WHEN year = ? THEN metric_value ELSE NULL END)
FROM activity_fact_metrics
WHERE user_id = ?
`)
	args := make([]interface{}, 0, 4+(len(keys)*2))
	args = append(args, year, year, userID)
	if excludeActivityID != 0 {
		query.WriteString("AND activity_id <> ?\n")
		args = append(args, excludeActivityID)
	}
	query.WriteString("AND (")
	for i, key := range keys {
		if i > 0 {
			query.WriteString(" OR ")
		}
		query.WriteString("(fact_id = ? AND metric_id = ?)")
		args = append(args, key.factID, key.metricID)
	}
	query.WriteString(")\nGROUP BY fact_id, metric_id")

	rows, err := s.db.QueryContext(ctx, query.String(), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var history UserFactMetricHistory
		var yearBest sql.NullFloat64
		if err := rows.Scan(
			&history.FactID,
			&history.MetricID,
			&history.AllTimeSeenCount,
			&history.AllTimeBestValue,
			&history.YearSeenCount,
			&yearBest,
		); err != nil {
			return nil, err
		}
		if yearBest.Valid {
			history.YearBestValue = yearBest.Float64
		}
		histories[history.FactID+":"+history.MetricID] = history
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return histories, nil
}

func (s *Store) loadActivityRoutePreviewPoints(ctx context.Context, activityIDs []int64, maxPoints int) (map[int64][]ActivityRoutePoint, error) {
	previews := make(map[int64][]ActivityRoutePoint, len(activityIDs))
	if len(activityIDs) == 0 {
		return previews, nil
	}
	if maxPoints <= 1 {
		maxPoints = 2
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(activityIDs)), ",")
	args := make([]interface{}, 0, len(activityIDs))
	for _, id := range activityIDs {
		args = append(args, id)
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT activity_id, lat, lon
FROM activity_points
WHERE activity_id IN (`+placeholders+`)
ORDER BY activity_id, seq
`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var (
		currentID  int64
		havePoints bool
		raw        []ActivityRoutePoint
	)
	flush := func() {
		if !havePoints {
			return
		}
		previews[currentID] = sampleActivityRoutePoints(raw, maxPoints)
	}

	for rows.Next() {
		var (
			activityID int64
			point      ActivityRoutePoint
		)
		if err := rows.Scan(&activityID, &point.Lat, &point.Lon); err != nil {
			return nil, err
		}

		if !havePoints {
			currentID = activityID
			havePoints = true
		} else if activityID != currentID {
			flush()
			currentID = activityID
			raw = raw[:0]
		}
		raw = append(raw, point)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	flush()
	return previews, nil
}

func sampleActivityRoutePoints(points []ActivityRoutePoint, maxPoints int) []ActivityRoutePoint {
	if len(points) == 0 {
		return nil
	}
	if maxPoints <= 1 {
		maxPoints = 2
	}
	if len(points) <= maxPoints {
		out := make([]ActivityRoutePoint, len(points))
		copy(out, points)
		return out
	}

	step := float64(len(points)-1) / float64(maxPoints-1)
	sampled := make([]ActivityRoutePoint, 0, maxPoints)
	lastIdx := -1
	for i := 0; i < maxPoints; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx <= lastIdx {
			idx = lastIdx + 1
		}
		if idx >= len(points) {
			idx = len(points) - 1
		}
		sampled = append(sampled, points[idx])
		lastIdx = idx
		if idx == len(points)-1 {
			break
		}
	}

	last := points[len(points)-1]
	if tail := sampled[len(sampled)-1]; tail != last {
		sampled = append(sampled, last)
	}
	return sampled
}

func (s *Store) ReplaceActivityStops(ctx context.Context, activityID int64, stops []ActivityStop, updatedAt time.Time) error {
	if updatedAt.IsZero() {
		updatedAt = time.Now()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		_ = tx.Rollback()
	}()

	if err = validateDerivedWrite(ctx, tx, activityID); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `
DELETE FROM activity_stops
WHERE activity_id = ?
`, activityID); err != nil {
		return err
	}

	if len(stops) == 0 {
		return tx.Commit()
	}

	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO activity_stops (
	activity_id, seq, lat, lon, start_seconds, duration_seconds,
	has_traffic_light, has_road_crossing, crossing_road, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, stop := range stops {
		hasLight := 0
		if stop.HasTrafficLight {
			hasLight = 1
		}
		hasCrossing := 0
		if stop.HasRoadCrossing {
			hasCrossing = 1
		}
		if _, err := stmt.ExecContext(
			ctx,
			activityID,
			stop.Seq,
			stop.Lat,
			stop.Lon,
			stop.StartSeconds,
			stop.DurationSeconds,
			hasLight,
			hasCrossing,
			stop.CrossingRoad,
			updatedAt.Unix(),
		); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ListActivitiesWithStats(ctx context.Context, userID int64, limit int) ([]ActivityWithStats, error) {
	return s.listActivitiesWithStats(ctx, userID, limit, time.Time{}, time.Time{})
}

func (s *Store) ListActivitiesWithStatsInRange(ctx context.Context, userID int64, start, end time.Time, limit int) ([]ActivityWithStats, error) {
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return nil, errors.New("valid activity range required")
	}
	return s.listActivitiesWithStats(ctx, userID, limit, start, end)
}

func (s *Store) listActivitiesWithStats(ctx context.Context, userID int64, limit int, start, end time.Time, cursor ...ActivityCursor) ([]ActivityWithStats, error) {
	if userID == 0 {
		userID = 1
	}
	if limit <= 0 {
		limit = 100
	}
	query := `
SELECT a.id,
	a.user_id,
	a.type,
	a.name,
	a.start_time,
	a.description,
	a.distance,
	a.moving_time,
	a.elevation_gain,
	a.average_power,
	a.average_heartrate,
	a.visibility,
	a.is_private,
	a.hide_from_home,
	a.hidden_by_rule,
	a.photo_url,
	s.stop_count,
	s.stop_total_seconds,
	s.traffic_light_stop_count,
	s.road_crossing_count,
 CASE WHEN a.streams_fetched=1 AND NOT EXISTS(SELECT 1 FROM activity_points p WHERE p.activity_id=a.id) THEN 'GPS data unavailable; route statistics cannot be calculated.' ELSE '' END,
 CASE
 WHEN s.activity_id IS NULL THEN CASE WHEN (SELECT status FROM jobs WHERE user_id=a.user_id AND activity_id=a.id AND type='process_activity' ORDER BY id DESC LIMIT 1) IN ('failed','blocked') THEN 'analysis_error' ELSE 'analysis_pending' END
 WHEN (SELECT status FROM jobs WHERE user_id=a.user_id AND activity_id=a.id AND type='enrich_activity' ORDER BY id DESC LIMIT 1) IN ('failed','blocked') THEN 'maps_error'
 WHEN (SELECT status FROM jobs WHERE user_id=a.user_id AND activity_id=a.id AND type='enrich_activity' ORDER BY id DESC LIMIT 1) IN ('queued','running','retry','waiting') THEN 'maps_pending'
 ELSE '' END
FROM activities a
LEFT JOIN activity_stats s ON s.activity_id = a.id
WHERE a.user_id = ?
`
	args := []any{userID}
	if !start.IsZero() || !end.IsZero() {
		query += `
	AND a.start_time >= ?
	AND a.start_time < ?
`
		args = append(args, start.Unix(), end.Unix())
	}
	if len(cursor) > 0 && cursor[0].ID > 0 {
		query += " AND (a.start_time < ? OR (a.start_time = ? AND a.id < ?))"
		args = append(args, cursor[0].StartUnix, cursor[0].StartUnix, cursor[0].ID)
	}
	query += `
ORDER BY a.start_time DESC,a.id DESC
LIMIT ?
`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanActivityWithStatsRows(rows)
}

func scanActivityWithStatsRows(rows *sql.Rows) ([]ActivityWithStats, error) {
	defer rows.Close()

	var activities []ActivityWithStats
	for rows.Next() {
		var item ActivityWithStats
		var startTime int64
		var isPrivate int
		var hideFromHome int
		var hiddenByRule int
		var stopCount sql.NullInt64
		var stopTotalSeconds sql.NullInt64
		var trafficLightStopCount sql.NullInt64
		var roadCrossingCount sql.NullInt64
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.Type,
			&item.Name,
			&startTime,
			&item.Description,
			&item.Distance,
			&item.MovingTime,
			&item.ElevationGain,
			&item.AveragePower,
			&item.AverageHeartRate,
			&item.Visibility,
			&isPrivate,
			&hideFromHome,
			&hiddenByRule,
			&item.PhotoURL,
			&stopCount,
			&stopTotalSeconds,
			&trafficLightStopCount,
			&roadCrossingCount,
			&item.GPSStatus,
			&item.ProcessingStatus,
		); err != nil {
			return nil, err
		}
		item.StartTime = time.Unix(startTime, 0)
		item.IsPrivate = isPrivate != 0
		item.HideFromHome = hideFromHome != 0
		item.HiddenByRule = hiddenByRule != 0
		if stopCount.Valid {
			item.HasStats = true
			item.StopCount = int(stopCount.Int64)
			item.StopTotalSeconds = int(stopTotalSeconds.Int64)
			item.TrafficLightStopCount = int(trafficLightStopCount.Int64)
			item.RoadCrossingCount = int(roadCrossingCount.Int64)
		}
		activities = append(activities, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return activities, nil
}

func (s *Store) UpsertActivityStats(ctx context.Context, activityID int64, stats stats.StopStats) error {
	updatedAt := time.Now()
	if !stats.UpdatedAt.IsZero() {
		updatedAt = stats.UpdatedAt
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = validateDerivedWrite(ctx, tx, activityID); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO activity_stats (activity_id, stop_count, stop_total_seconds, traffic_light_stop_count, road_crossing_count, effort_score, effort_version, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(activity_id) DO UPDATE SET
	stop_count = excluded.stop_count,
	stop_total_seconds = excluded.stop_total_seconds,
	traffic_light_stop_count = excluded.traffic_light_stop_count,
	road_crossing_count = excluded.road_crossing_count,
	effort_score = excluded.effort_score,
	effort_version = excluded.effort_version,
	updated_at = excluded.updated_at
`, activityID, stats.StopCount, stats.StopTotalSeconds, stats.TrafficLightStopCount, stats.RoadCrossingCount, stats.EffortScore, stats.EffortVersion, updatedAt.Unix())
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetActivityStats(ctx context.Context, activityID int64) (stats.StopStats, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT stop_count, stop_total_seconds, traffic_light_stop_count, road_crossing_count, effort_score, effort_version, updated_at
FROM activity_stats
WHERE activity_id = ?
`, activityID)
	var result stats.StopStats
	var updatedAt int64
	if err := row.Scan(&result.StopCount, &result.StopTotalSeconds, &result.TrafficLightStopCount, &result.RoadCrossingCount, &result.EffortScore, &result.EffortVersion, &updatedAt); err != nil {
		return stats.StopStats{}, err
	}
	result.UpdatedAt = time.Unix(updatedAt, 0)
	return result, nil
}

func (s *Store) GetActivity(ctx context.Context, activityID int64) (Activity, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, user_id, type, name, start_time, description, distance, moving_time, elevation_gain, average_power, device_watts, power_source_checked, athlete_count, average_heartrate, visibility, is_private, hide_from_home, hidden_by_rule, photo_url, updated_at
FROM activities
WHERE id = ?
`, activityID)
	var activity Activity
	var startTime int64
	var isPrivate int
	var hideFromHome int
	var hiddenByRule int
	var updatedAt int64
	var deviceWatts sql.NullBool
	var powerSourceChecked int
	if err := row.Scan(
		&activity.ID,
		&activity.UserID,
		&activity.Type,
		&activity.Name,
		&startTime,
		&activity.Description,
		&activity.Distance,
		&activity.MovingTime,
		&activity.ElevationGain,
		&activity.AveragePower,
		&deviceWatts,
		&powerSourceChecked,
		&activity.AthleteCount,
		&activity.AverageHeartRate,
		&activity.Visibility,
		&isPrivate,
		&hideFromHome,
		&hiddenByRule,
		&activity.PhotoURL,
		&updatedAt,
	); err != nil {
		return Activity{}, err
	}
	activity.StartTime = time.Unix(startTime, 0)
	if deviceWatts.Valid {
		activity.DeviceWatts = &deviceWatts.Bool
	}
	activity.PowerSourceChecked = powerSourceChecked != 0
	activity.IsPrivate = isPrivate != 0
	activity.HideFromHome = hideFromHome != 0
	activity.HiddenByRule = hiddenByRule != 0
	activity.UpdatedAt = time.Unix(updatedAt, 0)
	return activity, nil
}

func (s *Store) GetActivityForUser(ctx context.Context, userID, activityID int64) (Activity, error) {
	if userID == 0 {
		return Activity{}, errors.New("user id required")
	}
	row := s.db.QueryRowContext(ctx, `
SELECT id, user_id, type, name, start_time, description, distance, moving_time, elevation_gain, average_power, device_watts, power_source_checked, athlete_count, average_heartrate, visibility, is_private, hide_from_home, hidden_by_rule, photo_url, updated_at
FROM activities
WHERE id = ? AND user_id = ?
`, activityID, userID)
	var activity Activity
	var startTime int64
	var isPrivate int
	var hideFromHome int
	var hiddenByRule int
	var updatedAt int64
	var deviceWatts sql.NullBool
	var powerSourceChecked int
	if err := row.Scan(
		&activity.ID,
		&activity.UserID,
		&activity.Type,
		&activity.Name,
		&startTime,
		&activity.Description,
		&activity.Distance,
		&activity.MovingTime,
		&activity.ElevationGain,
		&activity.AveragePower,
		&deviceWatts,
		&powerSourceChecked,
		&activity.AthleteCount,
		&activity.AverageHeartRate,
		&activity.Visibility,
		&isPrivate,
		&hideFromHome,
		&hiddenByRule,
		&activity.PhotoURL,
		&updatedAt,
	); err != nil {
		return Activity{}, err
	}
	activity.StartTime = time.Unix(startTime, 0)
	if deviceWatts.Valid {
		activity.DeviceWatts = &deviceWatts.Bool
	}
	activity.PowerSourceChecked = powerSourceChecked != 0
	activity.IsPrivate = isPrivate != 0
	activity.HideFromHome = hideFromHome != 0
	activity.HiddenByRule = hiddenByRule != 0
	activity.UpdatedAt = time.Unix(updatedAt, 0)
	return activity, nil
}

func (s *Store) UpdateActivityHiddenByRule(ctx context.Context, activityID int64, hidden bool) error {
	if activityID == 0 {
		return errors.New("activity id required")
	}
	return s.updateActivityGuarded(ctx, activityID, `
UPDATE activities
SET hidden_by_rule = ?
WHERE id = ?
`, boolToInt(hidden), activityID)
}

func (s *Store) UpdateActivityHideFromHome(ctx context.Context, activityID int64, hideFromHome bool) error {
	if activityID == 0 {
		return errors.New("activity id required")
	}
	_, err := s.db.ExecContext(ctx, `
UPDATE activities
SET hide_from_home = ?,
	updated_at = ?
WHERE id = ?
`, boolToInt(hideFromHome), time.Now().Unix(), activityID)
	return err
}

func (s *Store) UpdateActivityDescriptionAndHideFromHome(ctx context.Context, activityID int64, description string, hideFromHome *bool) error {
	if activityID == 0 {
		return errors.New("activity id required")
	}
	updatedAt := time.Now().Unix()
	if hideFromHome == nil {
		return s.updateActivityGuarded(ctx, activityID, `
UPDATE activities
SET description = ?,
	updated_at = ?
WHERE id = ?
`, description, updatedAt, activityID)
	}
	return s.updateActivityGuarded(ctx, activityID, `
UPDATE activities
SET description = ?,
	hide_from_home = ?,
	updated_at = ?
WHERE id = ?
`, description, boolToInt(*hideFromHome), updatedAt, activityID)
}
