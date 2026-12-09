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

// Meal represents one logged meal satiety measurement.
type Meal struct {
	ID                int64
	UserID            int64
	RecordedAt        time.Time
	SatietyBefore     int
	SatietyAfter      int
	NextSatietyTarget *int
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

	const schema = `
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

	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}

	if err := ensureMealsNextTargetColumn(db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate meals next_satiety_target column: %w", err)
	}

	return &SQLiteStore{db: db}, nil
}

func ensureMealsNextTargetColumn(db *sql.DB) error {
	rows, err := db.Query(`PRAGMA table_info(meals)`)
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
		if name == "next_satiety_target" {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate meals table_info: %w", err)
	}

	if _, err := db.Exec(`ALTER TABLE meals ADD COLUMN next_satiety_target INTEGER CHECK(next_satiety_target IS NULL OR next_satiety_target BETWEEN 1 AND 10)`); err != nil {
		return fmt.Errorf("add next_satiety_target column: %w", err)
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

	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO meals (user_id, recorded_at, satiety_before, satiety_after, next_satiety_target) VALUES (?, ?, ?, ?, ?)`,
		meal.UserID,
		meal.RecordedAt.UTC().Unix(),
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
	b.WriteString(`SELECT id, user_id, recorded_at, satiety_before, satiety_after, next_satiety_target FROM meals WHERE user_id = ?`)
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
		var nextTarget sql.NullInt64
		if err := rows.Scan(&m.ID, &m.UserID, &ts, &m.SatietyBefore, &m.SatietyAfter, &nextTarget); err != nil {
			return nil, fmt.Errorf("scan meal row: %w", err)
		}
		m.RecordedAt = time.Unix(ts, 0).UTC()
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
	var nextTarget sql.NullInt64
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, user_id, recorded_at, satiety_before, satiety_after, next_satiety_target FROM meals WHERE user_id = ? ORDER BY recorded_at DESC, id DESC LIMIT 1`,
		userID,
	).Scan(&m.ID, &m.UserID, &ts, &m.SatietyBefore, &m.SatietyAfter, &nextTarget)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("query latest meal: %w", err)
	}
	m.RecordedAt = time.Unix(ts, 0).UTC()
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
