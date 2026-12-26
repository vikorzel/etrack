package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Pending meal status values (rows are archived in place and never deleted).
const (
	PendingStatusPending    = "pending"
	PendingStatusCompleted  = "completed"
	PendingStatusExpired    = "expired"
	PendingStatusSuperseded = "superseded"
)

var (
	// ErrMealNotFound is returned when a meal record does not exist for the user.
	ErrMealNotFound = errors.New("meal not found")
	// ErrSnackNotFound is returned when a snack record does not exist for the user.
	ErrSnackNotFound = errors.New("snack not found")
	// ErrPendingMealNotFound is returned when a pending meal does not exist for the user.
	ErrPendingMealNotFound = errors.New("pending meal not found")
	// ErrPendingMealAlreadyCompleted is returned when attempting to complete an already completed pending meal.
	ErrPendingMealAlreadyCompleted = errors.New("pending meal already completed")
	// ErrPendingMealExpired is returned when a pending meal is expired or superseded.
	ErrPendingMealExpired = errors.New("pending meal expired")
)

// RecordKind distinguishes meal and snack entries in combined history queries.
type RecordKind string

const (
	RecordKindMeal  RecordKind = "meal"
	RecordKindSnack RecordKind = "snack"
)

// Meal represents one logged meal satiety measurement.
type Meal struct {
	ID                int64
	UserID            int64
	RecordedAt        time.Time
	FinishedAt        *time.Time
	Backdated         bool
	SatietyBefore     int
	SatietyAfter      int
	NextSatietyTarget *int
}

// Snack represents one logged snack satiety measurement.
type Snack struct {
	ID            int64
	UserID        int64
	RecordedAt    time.Time
	SatietyBefore int
	Backdated     bool
}

// HistoryEntry represents one meal or snack row returned in unified history queries.
type HistoryEntry struct {
	Kind          RecordKind
	ID            int64
	UserID        int64
	RecordedAt    time.Time
	SatietyBefore int
	SatietyAfter  int
	Backdated     bool
}

// PendingMeal represents an in-progress meal awaiting a post-meal satiety rating.
type PendingMeal struct {
	ID            int64
	UserID        int64
	ChatID        int64
	Locale        string
	StartedAt     time.Time
	SatietyBefore int
	RemindAt      time.Time
	RemindedAt    *time.Time
	Status        string
}

// Weight represents one logged body-weight measurement in kilograms.
type Weight struct {
	ID         int64
	UserID     int64
	RecordedAt time.Time
	WeightKg   float64
}

// SQLiteStore persists meals in a local SQLite database.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore opens (or creates) a SQLite database at dbPath and ensures the schema exists.
func NewSQLiteStore(dbPath string) (*SQLiteStore, error) {
	if strings.TrimSpace(dbPath) == "" {
		return nil, errors.New("dbPath must not be empty")
	}

	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		dir := filepath.Dir(dbPath)
		if dir != "." && dir != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory %q: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", dbPath, err)
	}

	// Single writer connection keeps SQLite concurrency predictable without lock errors.
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite %q: %w", dbPath, err)
	}

	if _, err := db.Exec(`PRAGMA busy_timeout = 5000;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("set busy_timeout: %w", err)
	}

	// Best-effort WAL mode; falls back silently on filesystems (e.g. WSL 9P) where WAL is unsupported.
	_, _ = db.Exec(`PRAGMA journal_mode = WAL;`)

	if err := migrateSchema(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	return &SQLiteStore{db: db}, nil
}

func migrateSchema(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}

	if version < 1 {
		if err := migrateToV1(db); err != nil {
			return fmt.Errorf("migrate to v1: %w", err)
		}
		version = 1
	}
	if version < 2 {
		if err := migrateToV2(db); err != nil {
			return fmt.Errorf("migrate to v2: %w", err)
		}
		version = 2
	}
	if version < 3 {
		if err := migrateToV3(db); err != nil {
			return fmt.Errorf("migrate to v3: %w", err)
		}
	}
	return nil
}

func migrateToV1(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin v1 tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	const v1Schema = `
CREATE TABLE IF NOT EXISTS meals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	recorded_at INTEGER NOT NULL,
	satiety_before INTEGER NOT NULL CHECK(satiety_before BETWEEN 1 AND 10),
	satiety_after INTEGER NOT NULL CHECK(satiety_after BETWEEN 1 AND 10),
	next_satiety_target INTEGER CHECK(next_satiety_target IS NULL OR next_satiety_target BETWEEN 1 AND 10)
);
CREATE INDEX IF NOT EXISTS idx_meals_user_time ON meals(user_id, recorded_at);
CREATE TABLE IF NOT EXISTS weights (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	recorded_at INTEGER NOT NULL,
	weight_kg REAL NOT NULL CHECK(weight_kg > 0)
);
CREATE INDEX IF NOT EXISTS idx_weights_user_time ON weights(user_id, recorded_at);`

	if _, err := tx.Exec(v1Schema); err != nil {
		return fmt.Errorf("create v1 tables: %w", err)
	}
	if err := ensureMealsColumn(tx, "next_satiety_target", `ALTER TABLE meals ADD COLUMN next_satiety_target INTEGER CHECK(next_satiety_target IS NULL OR next_satiety_target BETWEEN 1 AND 10)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`PRAGMA user_version = 1`); err != nil {
		return fmt.Errorf("set user_version=1: %w", err)
	}
	return tx.Commit()
}

func migrateToV2(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin v2 tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := ensureMealsColumn(tx, "finished_at", `ALTER TABLE meals ADD COLUMN finished_at INTEGER`); err != nil {
		return err
	}
	if err := ensureMealsColumn(tx, "backdated", `ALTER TABLE meals ADD COLUMN backdated INTEGER NOT NULL DEFAULT 0`); err != nil {
		return err
	}

	const pendingSchema = `
CREATE TABLE IF NOT EXISTS pending_meals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	chat_id INTEGER NOT NULL,
	locale TEXT NOT NULL DEFAULT 'en',
	started_at INTEGER NOT NULL,
	satiety_before INTEGER NOT NULL CHECK(satiety_before BETWEEN 1 AND 10),
	remind_at INTEGER NOT NULL,
	reminded_at INTEGER,
	status TEXT NOT NULL CHECK(status IN ('pending', 'completed', 'expired', 'superseded'))
);
CREATE INDEX IF NOT EXISTS idx_pending_meals_user_status ON pending_meals(user_id, status);
CREATE INDEX IF NOT EXISTS idx_pending_meals_status_remind ON pending_meals(status, remind_at);`

	if _, err := tx.Exec(pendingSchema); err != nil {
		return fmt.Errorf("create pending_meals table: %w", err)
	}
	if _, err := tx.Exec(`PRAGMA user_version = 2`); err != nil {
		return fmt.Errorf("set user_version=2: %w", err)
	}
	return tx.Commit()
}

func migrateToV3(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin v3 tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	const snacksSchema = `
CREATE TABLE IF NOT EXISTS snacks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	recorded_at INTEGER NOT NULL,
	satiety_before INTEGER NOT NULL CHECK(satiety_before BETWEEN 1 AND 10),
	backdated INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_snacks_user_time ON snacks(user_id, recorded_at);`

	if _, err := tx.Exec(snacksSchema); err != nil {
		return fmt.Errorf("create snacks table: %w", err)
	}
	if _, err := tx.Exec(`PRAGMA user_version = 3`); err != nil {
		return fmt.Errorf("set user_version=3: %w", err)
	}
	return tx.Commit()
}

func ensureMealsColumn(tx *sql.Tx, columnName, alterSQL string) error {
	rows, err := tx.Query(`PRAGMA table_info(meals)`)
	if err != nil {
		return fmt.Errorf("inspect meals table: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return fmt.Errorf("scan meals table_info: %w", err)
		}
		if name == columnName {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate meals table_info: %w", err)
	}

	if _, err := tx.Exec(alterSQL); err != nil {
		return fmt.Errorf("add %s column: %w", columnName, err)
	}
	return nil
}

// Close closes the underlying database connection.
func (s *SQLiteStore) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// SaveMeal validates and inserts a meal record, returning its generated row ID.
func (s *SQLiteStore) SaveMeal(ctx context.Context, meal Meal) (int64, error) {
	if meal.UserID == 0 {
		return 0, errors.New("user_id must be non-zero")
	}
	if meal.SatietyBefore < 1 || meal.SatietyBefore > 10 {
		return 0, fmt.Errorf("satiety_before %d out of range [1, 10]", meal.SatietyBefore)
	}
	if meal.SatietyAfter < 1 || meal.SatietyAfter > 10 {
		return 0, fmt.Errorf("satiety_after %d out of range [1, 10]", meal.SatietyAfter)
	}
	var nextTarget any
	if meal.NextSatietyTarget != nil {
		if *meal.NextSatietyTarget < 1 || *meal.NextSatietyTarget > 10 {
			return 0, fmt.Errorf("next_satiety_target %d out of range [1, 10]", *meal.NextSatietyTarget)
		}
		nextTarget = *meal.NextSatietyTarget
	}
	if meal.RecordedAt.IsZero() {
		meal.RecordedAt = time.Now().UTC()
	}

	var finishedAt any
	if meal.FinishedAt != nil && !meal.FinishedAt.IsZero() {
		finishedAt = meal.FinishedAt.UTC().Unix()
	}
	backdated := 0
	if meal.Backdated {
		backdated = 1
	}

	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO meals (user_id, recorded_at, finished_at, backdated, satiety_before, satiety_after, next_satiety_target) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		meal.UserID,
		meal.RecordedAt.UTC().Unix(),
		finishedAt,
		backdated,
		meal.SatietyBefore,
		meal.SatietyAfter,
		nextTarget,
	)
	if err != nil {
		return 0, fmt.Errorf("insert meal: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read last insert id: %w", err)
	}
	return id, nil
}

// ListMeals returns all meals for userID within the half-open interval [from, to), ordered chronologically.
// Passing nil for from or to leaves that bound open.
func (s *SQLiteStore) ListMeals(ctx context.Context, userID int64, from, to *time.Time) ([]Meal, error) {
	if userID == 0 {
		return nil, errors.New("user_id must be non-zero")
	}

	var b strings.Builder
	b.WriteString(`SELECT id, user_id, recorded_at, finished_at, backdated, satiety_before, satiety_after, next_satiety_target FROM meals WHERE user_id = ?`)
	args := []any{userID}

	if from != nil {
		b.WriteString(` AND recorded_at >= ?`)
		args = append(args, from.UTC().Unix())
	}
	if to != nil {
		b.WriteString(` AND recorded_at < ?`)
		args = append(args, to.UTC().Unix())
	}
	b.WriteString(` ORDER BY recorded_at ASC, id ASC`)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("query meals: %w", err)
	}
	defer rows.Close()

	var meals []Meal
	for rows.Next() {
		var m Meal
		var ts int64
		var finishedAt sql.NullInt64
		var backdated int
		var nextTarget sql.NullInt64
		if err := rows.Scan(&m.ID, &m.UserID, &ts, &finishedAt, &backdated, &m.SatietyBefore, &m.SatietyAfter, &nextTarget); err != nil {
			return nil, fmt.Errorf("scan meal row: %w", err)
		}
		m.RecordedAt = time.Unix(ts, 0).UTC()
		if finishedAt.Valid {
			ft := time.Unix(finishedAt.Int64, 0).UTC()
			m.FinishedAt = &ft
		}
		m.Backdated = backdated != 0
		if nextTarget.Valid {
			val := int(nextTarget.Int64)
			m.NextSatietyTarget = &val
		}
		meals = append(meals, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate meal rows: %w", err)
	}
	return meals, nil
}

// LatestMeal returns the most recently recorded meal for userID, or nil if none exist.
func (s *SQLiteStore) LatestMeal(ctx context.Context, userID int64) (*Meal, error) {
	if userID == 0 {
		return nil, errors.New("user_id must be non-zero")
	}

	var m Meal
	var ts int64
	var finishedAt sql.NullInt64
	var backdated int
	var nextTarget sql.NullInt64
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, user_id, recorded_at, finished_at, backdated, satiety_before, satiety_after, next_satiety_target FROM meals WHERE user_id = ? ORDER BY recorded_at DESC, id DESC LIMIT 1`,
		userID,
	).Scan(&m.ID, &m.UserID, &ts, &finishedAt, &backdated, &m.SatietyBefore, &m.SatietyAfter, &nextTarget)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query latest meal: %w", err)
	}
	m.RecordedAt = time.Unix(ts, 0).UTC()
	if finishedAt.Valid {
		ft := time.Unix(finishedAt.Int64, 0).UTC()
		m.FinishedAt = &ft
	}
	m.Backdated = backdated != 0
	if nextTarget.Valid {
		val := int(nextTarget.Int64)
		m.NextSatietyTarget = &val
	}
	return &m, nil
}

// SetMealNextTarget saves the user's desired satiety level for the next meal on an existing meal record.
func (s *SQLiteStore) SetMealNextTarget(ctx context.Context, userID, mealID int64, target int) error {
	if userID == 0 {
		return errors.New("user_id must be non-zero")
	}
	if mealID <= 0 {
		return fmt.Errorf("meal_id %d must be positive", mealID)
	}
	if target < 1 || target > 10 {
		return fmt.Errorf("next_satiety_target %d out of range [1, 10]", target)
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE meals SET next_satiety_target = ? WHERE id = ? AND user_id = ?`,
		target,
		mealID,
		userID,
	)
	if err != nil {
		return fmt.Errorf("update next_satiety_target: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read rows affected: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("meal %d not found for user %d", mealID, userID)
	}
	return nil
}

// GetMeal returns a single meal record by ID and userID, or nil if not found.
func (s *SQLiteStore) GetMeal(ctx context.Context, userID, mealID int64) (*Meal, error) {
	if userID == 0 {
		return nil, errors.New("user_id must be non-zero")
	}
	if mealID <= 0 {
		return nil, fmt.Errorf("meal_id %d must be positive", mealID)
	}

	var (
		m          Meal
		ts         int64
		finishedAt sql.NullInt64
		backdated  int
		nextTarget sql.NullInt64
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, user_id, recorded_at, finished_at, backdated, satiety_before, satiety_after, next_satiety_target FROM meals WHERE id = ? AND user_id = ?`,
		mealID,
		userID,
	).Scan(&m.ID, &m.UserID, &ts, &finishedAt, &backdated, &m.SatietyBefore, &m.SatietyAfter, &nextTarget)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query meal: %w", err)
	}
	m.RecordedAt = time.Unix(ts, 0).UTC()
	if finishedAt.Valid {
		ft := time.Unix(finishedAt.Int64, 0).UTC()
		m.FinishedAt = &ft
	}
	m.Backdated = backdated != 0
	if nextTarget.Valid {
		val := int(nextTarget.Int64)
		m.NextSatietyTarget = &val
	}
	return &m, nil
}

// ListRecentMeals returns a page of meals for userID ordered newest-first (recorded_at DESC, id DESC)
// along with the total number of meals for that user.
func (s *SQLiteStore) ListRecentMeals(ctx context.Context, userID int64, limit, offset int) ([]Meal, int, error) {
	if userID == 0 {
		return nil, 0, errors.New("user_id must be non-zero")
	}
	if limit <= 0 {
		return nil, 0, fmt.Errorf("limit %d must be positive", limit)
	}
	if offset < 0 {
		return nil, 0, fmt.Errorf("offset %d must be non-negative", offset)
	}

	total, err := s.CountMeals(ctx, userID)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 || offset >= total {
		return nil, total, nil
	}

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, user_id, recorded_at, finished_at, backdated, satiety_before, satiety_after, next_satiety_target
		 FROM meals
		 WHERE user_id = ?
		 ORDER BY recorded_at DESC, id DESC
		 LIMIT ? OFFSET ?`,
		userID,
		limit,
		offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("query recent meals: %w", err)
	}
	defer rows.Close()

	var meals []Meal
	for rows.Next() {
		var (
			m          Meal
			ts         int64
			finishedAt sql.NullInt64
			backdated  int
			nextTarget sql.NullInt64
		)
		if err := rows.Scan(&m.ID, &m.UserID, &ts, &finishedAt, &backdated, &m.SatietyBefore, &m.SatietyAfter, &nextTarget); err != nil {
			return nil, 0, fmt.Errorf("scan recent meal row: %w", err)
		}
		m.RecordedAt = time.Unix(ts, 0).UTC()
		if finishedAt.Valid {
			ft := time.Unix(finishedAt.Int64, 0).UTC()
			m.FinishedAt = &ft
		}
		m.Backdated = backdated != 0
		if nextTarget.Valid {
			val := int(nextTarget.Int64)
			m.NextSatietyTarget = &val
		}
		meals = append(meals, m)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate recent meal rows: %w", err)
	}
	return meals, total, nil
}

// UpdateMeal updates recorded_at, satiety_before, and satiety_after for an existing meal owned by meal.UserID.
// Other metadata columns (finished_at, backdated, next_satiety_target) are preserved unchanged.
func (s *SQLiteStore) UpdateMeal(ctx context.Context, meal Meal) error {
	if meal.UserID == 0 {
		return errors.New("user_id must be non-zero")
	}
	if meal.ID <= 0 {
		return fmt.Errorf("meal_id %d must be positive", meal.ID)
	}
	if meal.RecordedAt.IsZero() {
		return errors.New("recorded_at must not be zero")
	}
	if meal.SatietyBefore < 1 || meal.SatietyBefore > 10 {
		return fmt.Errorf("satiety_before %d out of range [1, 10]", meal.SatietyBefore)
	}
	if meal.SatietyAfter < 1 || meal.SatietyAfter > 10 {
		return fmt.Errorf("satiety_after %d out of range [1, 10]", meal.SatietyAfter)
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE meals SET recorded_at = ?, satiety_before = ?, satiety_after = ? WHERE id = ? AND user_id = ?`,
		meal.RecordedAt.UTC().Unix(),
		meal.SatietyBefore,
		meal.SatietyAfter,
		meal.ID,
		meal.UserID,
	)
	if err != nil {
		return fmt.Errorf("update meal: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read updated meal rows affected: %w", err)
	}
	if affected == 0 {
		return ErrMealNotFound
	}
	return nil
}

// DeleteMeal permanently deletes a meal record owned by userID.
func (s *SQLiteStore) DeleteMeal(ctx context.Context, userID, mealID int64) error {
	if userID == 0 {
		return errors.New("user_id must be non-zero")
	}
	if mealID <= 0 {
		return fmt.Errorf("meal_id %d must be positive", mealID)
	}

	res, err := s.db.ExecContext(
		ctx,
		`DELETE FROM meals WHERE id = ? AND user_id = ?`,
		mealID,
		userID,
	)
	if err != nil {
		return fmt.Errorf("delete meal: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted meal rows affected: %w", err)
	}
	if affected == 0 {
		return ErrMealNotFound
	}
	return nil
}

// CountMeals returns the total number of persisted meal records for userID.
func (s *SQLiteStore) CountMeals(ctx context.Context, userID int64) (int, error) {
	if userID == 0 {
		return 0, errors.New("user_id must be non-zero")
	}

	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM meals WHERE user_id = ?`, userID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count meals: %w", err)
	}
	return count, nil
}

// CountMealsSinceLastWeight returns the number of meals recorded for userID strictly after
// their latest weight entry, or the total number of meals if no weight has been recorded yet.
func (s *SQLiteStore) CountMealsSinceLastWeight(ctx context.Context, userID int64) (int, error) {
	if userID == 0 {
		return 0, errors.New("user_id must be non-zero")
	}

	const query = `
WITH last_weight AS (
	SELECT MAX(recorded_at) AS ts FROM weights WHERE user_id = ?
)
SELECT COUNT(*)
FROM meals, last_weight
WHERE meals.user_id = ?
  AND (last_weight.ts IS NULL OR meals.recorded_at > last_weight.ts)`

	var count int
	if err := s.db.QueryRowContext(ctx, query, userID, userID).Scan(&count); err != nil {
		return 0, fmt.Errorf("count meals since last weight: %w", err)
	}
	return count, nil
}

// SaveWeight validates and inserts a body-weight record, returning its generated row ID.
func (s *SQLiteStore) SaveWeight(ctx context.Context, weight Weight) (int64, error) {
	if weight.UserID == 0 {
		return 0, errors.New("user_id must be non-zero")
	}
	if math.IsNaN(weight.WeightKg) || math.IsInf(weight.WeightKg, 0) || weight.WeightKg <= 0 || weight.WeightKg > 500 {
		return 0, fmt.Errorf("weight_kg %v out of range (0, 500]", weight.WeightKg)
	}
	if weight.RecordedAt.IsZero() {
		weight.RecordedAt = time.Now().UTC()
	}

	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO weights (user_id, recorded_at, weight_kg) VALUES (?, ?, ?)`,
		weight.UserID,
		weight.RecordedAt.UTC().Unix(),
		weight.WeightKg,
	)
	if err != nil {
		return 0, fmt.Errorf("insert weight: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read last insert id: %w", err)
	}
	return id, nil
}

// ListWeights returns all weight records for userID within the half-open interval [from, to), ordered chronologically.
// Passing nil for from or to leaves that bound open.
func (s *SQLiteStore) ListWeights(ctx context.Context, userID int64, from, to *time.Time) ([]Weight, error) {
	if userID == 0 {
		return nil, errors.New("user_id must be non-zero")
	}

	var b strings.Builder
	b.WriteString(`SELECT id, user_id, recorded_at, weight_kg FROM weights WHERE user_id = ?`)
	args := []any{userID}

	if from != nil {
		b.WriteString(` AND recorded_at >= ?`)
		args = append(args, from.UTC().Unix())
	}
	if to != nil {
		b.WriteString(` AND recorded_at < ?`)
		args = append(args, to.UTC().Unix())
	}
	b.WriteString(` ORDER BY recorded_at ASC, id ASC`)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("query weights: %w", err)
	}
	defer rows.Close()

	var weights []Weight
	for rows.Next() {
		var w Weight
		var ts int64
		if err := rows.Scan(&w.ID, &w.UserID, &ts, &w.WeightKg); err != nil {
			return nil, fmt.Errorf("scan weight row: %w", err)
		}
		w.RecordedAt = time.Unix(ts, 0).UTC()
		weights = append(weights, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate weight rows: %w", err)
	}
	return weights, nil
}

// CreatePendingMeal supersedes any existing pending meal for the user and inserts a new pending row.
func (s *SQLiteStore) CreatePendingMeal(ctx context.Context, pm PendingMeal) (int64, error) {
	if pm.UserID == 0 {
		return 0, errors.New("user_id must be non-zero")
	}
	if pm.SatietyBefore < 1 || pm.SatietyBefore > 10 {
		return 0, fmt.Errorf("satiety_before %d out of range [1, 10]", pm.SatietyBefore)
	}
	if pm.ChatID == 0 {
		pm.ChatID = pm.UserID
	}
	if strings.TrimSpace(pm.Locale) == "" {
		pm.Locale = "en"
	}
	if pm.StartedAt.IsZero() {
		pm.StartedAt = time.Now().UTC()
	}
	if pm.RemindAt.IsZero() {
		pm.RemindAt = pm.StartedAt
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin create pending meal tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE pending_meals SET status = ? WHERE user_id = ? AND status = ?`,
		PendingStatusSuperseded,
		pm.UserID,
		PendingStatusPending,
	); err != nil {
		return 0, fmt.Errorf("supersede existing pending meals: %w", err)
	}

	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO pending_meals (user_id, chat_id, locale, started_at, satiety_before, remind_at, reminded_at, status) VALUES (?, ?, ?, ?, ?, ?, NULL, ?)`,
		pm.UserID,
		pm.ChatID,
		pm.Locale,
		pm.StartedAt.UTC().Unix(),
		pm.SatietyBefore,
		pm.RemindAt.UTC().Unix(),
		PendingStatusPending,
	)
	if err != nil {
		return 0, fmt.Errorf("insert pending meal: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read pending meal last insert id: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit create pending meal tx: %w", err)
	}
	return id, nil
}

// GetPendingMeal returns a pending meal row by ID and userID, or nil if not found.
func (s *SQLiteStore) GetPendingMeal(ctx context.Context, userID, pendingID int64) (*PendingMeal, error) {
	if userID == 0 {
		return nil, errors.New("user_id must be non-zero")
	}
	if pendingID <= 0 {
		return nil, fmt.Errorf("pending_id %d must be positive", pendingID)
	}

	var (
		pm         PendingMeal
		startedAt  int64
		remindAt   int64
		remindedAt sql.NullInt64
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, user_id, chat_id, locale, started_at, satiety_before, remind_at, reminded_at, status FROM pending_meals WHERE id = ? AND user_id = ?`,
		pendingID,
		userID,
	).Scan(&pm.ID, &pm.UserID, &pm.ChatID, &pm.Locale, &startedAt, &pm.SatietyBefore, &remindAt, &remindedAt, &pm.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query pending meal: %w", err)
	}
	pm.StartedAt = time.Unix(startedAt, 0).UTC()
	pm.RemindAt = time.Unix(remindAt, 0).UTC()
	if remindedAt.Valid {
		t := time.Unix(remindedAt.Int64, 0).UTC()
		pm.RemindedAt = &t
	}
	return &pm, nil
}

// CancelPendingMeal closes an active pending meal as superseded without deleting it.
func (s *SQLiteStore) CancelPendingMeal(ctx context.Context, userID, pendingID int64) error {
	if userID == 0 {
		return errors.New("user_id must be non-zero")
	}
	if pendingID <= 0 {
		return fmt.Errorf("pending_id %d must be positive", pendingID)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin cancel pending meal tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	err = tx.QueryRowContext(
		ctx,
		`SELECT status FROM pending_meals WHERE id = ? AND user_id = ?`,
		pendingID,
		userID,
	).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPendingMealNotFound
	}
	if err != nil {
		return fmt.Errorf("query pending meal status: %w", err)
	}

	switch status {
	case PendingStatusCompleted:
		return ErrPendingMealAlreadyCompleted
	case PendingStatusPending:
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE pending_meals SET status = ? WHERE id = ? AND user_id = ? AND status = ?`,
			PendingStatusSuperseded,
			pendingID,
			userID,
			PendingStatusPending,
		); err != nil {
			return fmt.Errorf("cancel pending meal: %w", err)
		}
		return tx.Commit()
	default:
		return ErrPendingMealExpired
	}
}

// ListDuePendingMeals returns pending meals whose remind_at <= now and reminded_at IS NULL.
func (s *SQLiteStore) ListDuePendingMeals(ctx context.Context, now time.Time) ([]PendingMeal, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, user_id, chat_id, locale, started_at, satiety_before, remind_at, reminded_at, status
		 FROM pending_meals
		 WHERE status = ? AND remind_at <= ? AND reminded_at IS NULL
		 ORDER BY remind_at ASC, id ASC`,
		PendingStatusPending,
		now.UTC().Unix(),
	)
	if err != nil {
		return nil, fmt.Errorf("query due pending meals: %w", err)
	}
	defer rows.Close()

	var result []PendingMeal
	for rows.Next() {
		var (
			pm         PendingMeal
			startedAt  int64
			remindAt   int64
			remindedAt sql.NullInt64
		)
		if err := rows.Scan(&pm.ID, &pm.UserID, &pm.ChatID, &pm.Locale, &startedAt, &pm.SatietyBefore, &remindAt, &remindedAt, &pm.Status); err != nil {
			return nil, fmt.Errorf("scan due pending meal: %w", err)
		}
		pm.StartedAt = time.Unix(startedAt, 0).UTC()
		pm.RemindAt = time.Unix(remindAt, 0).UTC()
		if remindedAt.Valid {
			t := time.Unix(remindedAt.Int64, 0).UTC()
			pm.RemindedAt = &t
		}
		result = append(result, pm)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate due pending meals: %w", err)
	}
	return result, nil
}

// MarkPendingMealReminded records reminded_at on a pending meal so it is not reminded again.
func (s *SQLiteStore) MarkPendingMealReminded(ctx context.Context, pendingID int64, remindedAt time.Time) error {
	if pendingID <= 0 {
		return fmt.Errorf("pending_id %d must be positive", pendingID)
	}
	if _, err := s.db.ExecContext(
		ctx,
		`UPDATE pending_meals SET reminded_at = ? WHERE id = ? AND status = ? AND reminded_at IS NULL`,
		remindedAt.UTC().Unix(),
		pendingID,
		PendingStatusPending,
	); err != nil {
		return fmt.Errorf("mark pending meal reminded: %w", err)
	}
	return nil
}

// ExpirePendingMeals transitions all pending meals with started_at <= cutoff to expired.
func (s *SQLiteStore) ExpirePendingMeals(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE pending_meals SET status = ? WHERE status = ? AND started_at <= ?`,
		PendingStatusExpired,
		PendingStatusPending,
		cutoff.UTC().Unix(),
	)
	if err != nil {
		return 0, fmt.Errorf("expire pending meals: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("read expired rows affected: %w", err)
	}
	return affected, nil
}

// CompletePendingMeal atomically marks a pending meal completed and inserts the final meal record.
func (s *SQLiteStore) CompletePendingMeal(
	ctx context.Context,
	userID, pendingID int64,
	satietyAfter int,
	finishedAt, expiryCutoff time.Time,
) (mealID int64, startedAt time.Time, satietyBefore int, err error) {
	if userID == 0 {
		return 0, time.Time{}, 0, errors.New("user_id must be non-zero")
	}
	if pendingID <= 0 {
		return 0, time.Time{}, 0, fmt.Errorf("pending_id %d must be positive", pendingID)
	}
	if satietyAfter < 1 || satietyAfter > 10 {
		return 0, time.Time{}, 0, fmt.Errorf("satiety_after %d out of range [1, 10]", satietyAfter)
	}
	if finishedAt.IsZero() {
		finishedAt = time.Now().UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, time.Time{}, 0, fmt.Errorf("begin complete pending meal tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var (
		startedAtUnix int64
		before        int
		status        string
	)
	err = tx.QueryRowContext(
		ctx,
		`SELECT started_at, satiety_before, status FROM pending_meals WHERE id = ? AND user_id = ?`,
		pendingID,
		userID,
	).Scan(&startedAtUnix, &before, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, 0, ErrPendingMealNotFound
	}
	if err != nil {
		return 0, time.Time{}, 0, fmt.Errorf("query pending meal: %w", err)
	}

	if status == PendingStatusCompleted {
		return 0, time.Time{}, 0, ErrPendingMealAlreadyCompleted
	}
	if status != PendingStatusPending {
		return 0, time.Time{}, 0, ErrPendingMealExpired
	}

	if !expiryCutoff.IsZero() && startedAtUnix <= expiryCutoff.UTC().Unix() {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE pending_meals SET status = ? WHERE id = ? AND user_id = ? AND status = ?`,
			PendingStatusExpired,
			pendingID,
			userID,
			PendingStatusPending,
		); err != nil {
			return 0, time.Time{}, 0, fmt.Errorf("expire stale pending meal: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return 0, time.Time{}, 0, fmt.Errorf("commit stale pending meal expiry: %w", err)
		}
		return 0, time.Time{}, 0, ErrPendingMealExpired
	}

	updRes, err := tx.ExecContext(
		ctx,
		`UPDATE pending_meals SET status = ? WHERE id = ? AND user_id = ? AND status = ?`,
		PendingStatusCompleted,
		pendingID,
		userID,
		PendingStatusPending,
	)
	if err != nil {
		return 0, time.Time{}, 0, fmt.Errorf("update pending meal status: %w", err)
	}
	affected, err := updRes.RowsAffected()
	if err != nil {
		return 0, time.Time{}, 0, fmt.Errorf("read pending meal rows affected: %w", err)
	}
	if affected == 0 {
		return 0, time.Time{}, 0, ErrPendingMealAlreadyCompleted
	}

	insRes, err := tx.ExecContext(
		ctx,
		`INSERT INTO meals (user_id, recorded_at, finished_at, backdated, satiety_before, satiety_after, next_satiety_target) VALUES (?, ?, ?, 0, ?, ?, NULL)`,
		userID,
		startedAtUnix,
		finishedAt.UTC().Unix(),
		before,
		satietyAfter,
	)
	if err != nil {
		return 0, time.Time{}, 0, fmt.Errorf("insert completed meal: %w", err)
	}
	mealID, err = insRes.LastInsertId()
	if err != nil {
		return 0, time.Time{}, 0, fmt.Errorf("read meal last insert id: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, time.Time{}, 0, fmt.Errorf("commit complete pending meal tx: %w", err)
	}
	return mealID, time.Unix(startedAtUnix, 0).UTC(), before, nil
}

// SaveSnack validates and inserts a snack record, returning its generated row ID.
func (s *SQLiteStore) SaveSnack(ctx context.Context, snack Snack) (int64, error) {
	if snack.UserID == 0 {
		return 0, errors.New("user_id must be non-zero")
	}
	if snack.SatietyBefore < 1 || snack.SatietyBefore > 10 {
		return 0, fmt.Errorf("satiety_before %d out of range [1, 10]", snack.SatietyBefore)
	}
	if snack.RecordedAt.IsZero() {
		snack.RecordedAt = time.Now().UTC()
	}

	backdated := 0
	if snack.Backdated {
		backdated = 1
	}

	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO snacks (user_id, recorded_at, satiety_before, backdated) VALUES (?, ?, ?, ?)`,
		snack.UserID,
		snack.RecordedAt.UTC().Unix(),
		snack.SatietyBefore,
		backdated,
	)
	if err != nil {
		return 0, fmt.Errorf("insert snack: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("read snack last insert id: %w", err)
	}
	return id, nil
}

// GetSnack returns a single snack record by ID and userID, or nil if not found.
func (s *SQLiteStore) GetSnack(ctx context.Context, userID, snackID int64) (*Snack, error) {
	if userID == 0 {
		return nil, errors.New("user_id must be non-zero")
	}
	if snackID <= 0 {
		return nil, fmt.Errorf("snack_id %d must be positive", snackID)
	}

	var (
		sn        Snack
		ts        int64
		backdated int
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, user_id, recorded_at, satiety_before, backdated FROM snacks WHERE id = ? AND user_id = ?`,
		snackID,
		userID,
	).Scan(&sn.ID, &sn.UserID, &ts, &sn.SatietyBefore, &backdated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query snack: %w", err)
	}
	sn.RecordedAt = time.Unix(ts, 0).UTC()
	sn.Backdated = backdated != 0
	return &sn, nil
}

// ListSnacks returns all snacks for userID within the half-open interval [from, to), ordered chronologically.
// Passing nil for from or to leaves that bound open.
func (s *SQLiteStore) ListSnacks(ctx context.Context, userID int64, from, to *time.Time) ([]Snack, error) {
	if userID == 0 {
		return nil, errors.New("user_id must be non-zero")
	}

	var b strings.Builder
	b.WriteString(`SELECT id, user_id, recorded_at, satiety_before, backdated FROM snacks WHERE user_id = ?`)
	args := []any{userID}

	if from != nil {
		b.WriteString(` AND recorded_at >= ?`)
		args = append(args, from.UTC().Unix())
	}
	if to != nil {
		b.WriteString(` AND recorded_at < ?`)
		args = append(args, to.UTC().Unix())
	}
	b.WriteString(` ORDER BY recorded_at ASC, id ASC`)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("query snacks: %w", err)
	}
	defer rows.Close()

	var snacks []Snack
	for rows.Next() {
		var (
			sn        Snack
			ts        int64
			backdated int
		)
		if err := rows.Scan(&sn.ID, &sn.UserID, &ts, &sn.SatietyBefore, &backdated); err != nil {
			return nil, fmt.Errorf("scan snack row: %w", err)
		}
		sn.RecordedAt = time.Unix(ts, 0).UTC()
		sn.Backdated = backdated != 0
		snacks = append(snacks, sn)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate snack rows: %w", err)
	}
	return snacks, nil
}

// UpdateSnack updates recorded_at and satiety_before for an existing snack owned by snack.UserID.
// The backdated flag is preserved unchanged.
func (s *SQLiteStore) UpdateSnack(ctx context.Context, snack Snack) error {
	if snack.UserID == 0 {
		return errors.New("user_id must be non-zero")
	}
	if snack.ID <= 0 {
		return fmt.Errorf("snack_id %d must be positive", snack.ID)
	}
	if snack.RecordedAt.IsZero() {
		return errors.New("recorded_at must not be zero")
	}
	if snack.SatietyBefore < 1 || snack.SatietyBefore > 10 {
		return fmt.Errorf("satiety_before %d out of range [1, 10]", snack.SatietyBefore)
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE snacks SET recorded_at = ?, satiety_before = ? WHERE id = ? AND user_id = ?`,
		snack.RecordedAt.UTC().Unix(),
		snack.SatietyBefore,
		snack.ID,
		snack.UserID,
	)
	if err != nil {
		return fmt.Errorf("update snack: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read updated snack rows affected: %w", err)
	}
	if affected == 0 {
		return ErrSnackNotFound
	}
	return nil
}

// DeleteSnack permanently deletes a snack record owned by userID.
func (s *SQLiteStore) DeleteSnack(ctx context.Context, userID, snackID int64) error {
	if userID == 0 {
		return errors.New("user_id must be non-zero")
	}
	if snackID <= 0 {
		return fmt.Errorf("snack_id %d must be positive", snackID)
	}

	res, err := s.db.ExecContext(
		ctx,
		`DELETE FROM snacks WHERE id = ? AND user_id = ?`,
		snackID,
		userID,
	)
	if err != nil {
		return fmt.Errorf("delete snack: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted snack rows affected: %w", err)
	}
	if affected == 0 {
		return ErrSnackNotFound
	}
	return nil
}

// ListRecentHistory returns a page of combined meal and snack records for userID ordered newest-first
// (recorded_at DESC, kind ASC, id DESC) along with the combined total count.
func (s *SQLiteStore) ListRecentHistory(ctx context.Context, userID int64, limit, offset int) ([]HistoryEntry, int, error) {
	if userID == 0 {
		return nil, 0, errors.New("user_id must be non-zero")
	}
	if limit <= 0 {
		return nil, 0, fmt.Errorf("limit %d must be positive", limit)
	}
	if offset < 0 {
		return nil, 0, fmt.Errorf("offset %d must be non-negative", offset)
	}

	var total int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT (SELECT COUNT(*) FROM meals WHERE user_id = ?) + (SELECT COUNT(*) FROM snacks WHERE user_id = ?)`,
		userID,
		userID,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count history entries: %w", err)
	}
	if total == 0 || offset >= total {
		return nil, total, nil
	}

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT 'meal' AS kind, id, user_id, recorded_at, satiety_before, satiety_after, backdated
		 FROM meals
		 WHERE user_id = ?
		 UNION ALL
		 SELECT 'snack' AS kind, id, user_id, recorded_at, satiety_before, 0 AS satiety_after, backdated
		 FROM snacks
		 WHERE user_id = ?
		 ORDER BY recorded_at DESC, kind ASC, id DESC
		 LIMIT ? OFFSET ?`,
		userID,
		userID,
		limit,
		offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("query recent history: %w", err)
	}
	defer rows.Close()

	var entries []HistoryEntry
	for rows.Next() {
		var (
			e         HistoryEntry
			kind      string
			ts        int64
			backdated int
		)
		if err := rows.Scan(&kind, &e.ID, &e.UserID, &ts, &e.SatietyBefore, &e.SatietyAfter, &backdated); err != nil {
			return nil, 0, fmt.Errorf("scan recent history row: %w", err)
		}
		e.Kind = RecordKind(kind)
		e.RecordedAt = time.Unix(ts, 0).UTC()
		e.Backdated = backdated != 0
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate recent history rows: %w", err)
	}
	return entries, total, nil
}

