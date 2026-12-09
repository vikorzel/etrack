package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *SQLiteStore {
	t.Helper()
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})
	return store
}

func TestSaveAndListMealsWithIsolationAndBounds(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	t1 := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 15, 13, 30, 0, 0, time.UTC)
	t3 := time.Date(2026, 11, 20, 20, 0, 0, 0, time.UTC)

	id1, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: t1, SatietyBefore: 3, SatietyAfter: 8})
	if err != nil {
		t.Fatalf("SaveMeal t1: %v", err)
	}
	id2, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: t2, SatietyBefore: 4, SatietyAfter: 7})
	if err != nil {
		t.Fatalf("SaveMeal t2: %v", err)
	}
	if _, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: t3, SatietyBefore: 2, SatietyAfter: 9}); err != nil {
		t.Fatalf("SaveMeal t3: %v", err)
	}
	// Different user must stay isolated.
	if _, err := store.SaveMeal(ctx, Meal{UserID: 200, RecordedAt: t2, SatietyBefore: 5, SatietyAfter: 6}); err != nil {
		t.Fatalf("SaveMeal user 200: %v", err)
	}

	if id1 == 0 || id2 == 0 || id1 == id2 {
		t.Fatalf("unexpected generated IDs: id1=%d id2=%d", id1, id2)
	}

	allUser100, err := store.ListMeals(ctx, 100, nil, nil)
	if err != nil {
		t.Fatalf("ListMeals all: %v", err)
	}
	if len(allUser100) != 3 {
		t.Fatalf("len(allUser100) = %d, want 3", len(allUser100))
	}

	// Half-open [t1, t3): includes t1 and t2, excludes t3.
	bounded, err := store.ListMeals(ctx, 100, &t1, &t3)
	if err != nil {
		t.Fatalf("ListMeals bounded: %v", err)
	}
	if len(bounded) != 2 {
		t.Fatalf("len(bounded) = %d, want 2", len(bounded))
	}
	if !bounded[0].RecordedAt.Equal(t1) || !bounded[1].RecordedAt.Equal(t2) {
		t.Fatalf("unexpected bounded timestamps: %+v", bounded)
	}

	user200, err := store.ListMeals(ctx, 200, nil, nil)
	if err != nil {
		t.Fatalf("ListMeals user 200: %v", err)
	}
	if len(user200) != 1 || user200[0].SatietyBefore != 5 {
		t.Fatalf("unexpected user200 meals: %+v", user200)
	}
}

func TestSaveMealRejectsInvalidSatiety(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	cases := []Meal{
		{UserID: 0, SatietyBefore: 5, SatietyAfter: 7},
		{UserID: 1, SatietyBefore: 0, SatietyAfter: 7},
		{UserID: 1, SatietyBefore: 11, SatietyAfter: 7},
		{UserID: 1, SatietyBefore: 5, SatietyAfter: 0},
		{UserID: 1, SatietyBefore: 5, SatietyAfter: 11},
	}
	for i, tc := range cases {
		if _, err := store.SaveMeal(ctx, tc); err == nil {
			t.Errorf("case %d (%+v): expected validation error, got nil", i, tc)
		}
	}
}

func TestCountMealsIsolationAndValidation(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	if _, err := store.CountMeals(ctx, 0); err == nil {
		t.Fatal("expected error for user_id=0")
	}

	count, err := store.CountMeals(ctx, 100)
	if err != nil || count != 0 {
		t.Fatalf("CountMeals(100) = %d, %v; want 0, nil", count, err)
	}

	for i := 0; i < 3; i++ {
		if _, err := store.SaveMeal(ctx, Meal{UserID: 100, SatietyBefore: 3, SatietyAfter: 7}); err != nil {
			t.Fatalf("SaveMeal user 100 #%d: %v", i, err)
		}
	}
	if _, err := store.SaveMeal(ctx, Meal{UserID: 200, SatietyBefore: 4, SatietyAfter: 8}); err != nil {
		t.Fatalf("SaveMeal user 200: %v", err)
	}

	count100, err := store.CountMeals(ctx, 100)
	if err != nil || count100 != 3 {
		t.Fatalf("CountMeals(100) = %d, %v; want 3, nil", count100, err)
	}
	count200, err := store.CountMeals(ctx, 200)
	if err != nil || count200 != 1 {
		t.Fatalf("CountMeals(200) = %d, %v; want 1, nil", count200, err)
	}
}

func TestCountMealsSinceLastWeight(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	if _, err := store.CountMealsSinceLastWeight(ctx, 0); err == nil {
		t.Fatal("expected error for user_id=0")
	}

	// No meals and no weights -> 0.
	count, err := store.CountMealsSinceLastWeight(ctx, 100)
	if err != nil || count != 0 {
		t.Fatalf("CountMealsSinceLastWeight(100) = %d, %v; want 0, nil", count, err)
	}

	base := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)

	// 4 meals with no weight recorded yet -> 4.
	for i := 0; i < 4; i++ {
		if _, err := store.SaveMeal(ctx, Meal{
			UserID:        100,
			RecordedAt:    base.Add(time.Duration(i) * time.Minute),
			SatietyBefore: 3,
			SatietyAfter:  7,
		}); err != nil {
			t.Fatalf("SaveMeal #%d: %v", i, err)
		}
	}
	count, err = store.CountMealsSinceLastWeight(ctx, 100)
	if err != nil || count != 4 {
		t.Fatalf("CountMealsSinceLastWeight(100) before weight = %d, %v; want 4, nil", count, err)
	}

	// Weight recorded by another user does not affect user 100.
	if _, err := store.SaveWeight(ctx, Weight{
		UserID:     200,
		RecordedAt: base.Add(5 * time.Minute),
		WeightKg:   65.0,
	}); err != nil {
		t.Fatalf("SaveWeight user 200: %v", err)
	}
	count, err = store.CountMealsSinceLastWeight(ctx, 100)
	if err != nil || count != 4 {
		t.Fatalf("CountMealsSinceLastWeight(100) after user 200 weight = %d, %v; want 4, nil", count, err)
	}

	// User 100 records a weight at the same second as meal #4 -> 0 meals since last weight.
	if _, err := store.SaveWeight(ctx, Weight{
		UserID:     100,
		RecordedAt: base.Add(3 * time.Minute),
		WeightKg:   72.5,
	}); err != nil {
		t.Fatalf("SaveWeight user 100: %v", err)
	}
	count, err = store.CountMealsSinceLastWeight(ctx, 100)
	if err != nil || count != 0 {
		t.Fatalf("CountMealsSinceLastWeight(100) right after weight = %d, %v; want 0, nil", count, err)
	}

	// 2 meals strictly after the weight -> 2.
	for i := 1; i <= 2; i++ {
		if _, err := store.SaveMeal(ctx, Meal{
			UserID:        100,
			RecordedAt:    base.Add(time.Duration(3+i) * time.Minute),
			SatietyBefore: 4,
			SatietyAfter:  8,
		}); err != nil {
			t.Fatalf("SaveMeal after weight #%d: %v", i, err)
		}
	}
	count, err = store.CountMealsSinceLastWeight(ctx, 100)
	if err != nil || count != 2 {
		t.Fatalf("CountMealsSinceLastWeight(100) after 2 new meals = %d, %v; want 2, nil", count, err)
	}
}

func TestSaveAndListWeightsWithIsolationAndBounds(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	t1 := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 15, 13, 30, 0, 0, time.UTC)
	t3 := time.Date(2026, 11, 20, 20, 0, 0, 0, time.UTC)

	id1, err := store.SaveWeight(ctx, Weight{UserID: 100, RecordedAt: t1, WeightKg: 75.4})
	if err != nil {
		t.Fatalf("SaveWeight t1: %v", err)
	}
	id2, err := store.SaveWeight(ctx, Weight{UserID: 100, RecordedAt: t2, WeightKg: 74.8})
	if err != nil {
		t.Fatalf("SaveWeight t2: %v", err)
	}
	if _, err := store.SaveWeight(ctx, Weight{UserID: 100, RecordedAt: t3, WeightKg: 74.2}); err != nil {
		t.Fatalf("SaveWeight t3: %v", err)
	}
	if _, err := store.SaveWeight(ctx, Weight{UserID: 200, RecordedAt: t2, WeightKg: 62.0}); err != nil {
		t.Fatalf("SaveWeight user 200: %v", err)
	}

	if id1 == 0 || id2 == 0 || id1 == id2 {
		t.Fatalf("unexpected generated weight IDs: id1=%d id2=%d", id1, id2)
	}

	all100, err := store.ListWeights(ctx, 100, nil, nil)
	if err != nil {
		t.Fatalf("ListWeights all: %v", err)
	}
	if len(all100) != 3 || all100[0].WeightKg != 75.4 || all100[2].WeightKg != 74.2 {
		t.Fatalf("unexpected all100 weights: %+v", all100)
	}

	bounded, err := store.ListWeights(ctx, 100, &t1, &t3)
	if err != nil {
		t.Fatalf("ListWeights bounded: %v", err)
	}
	if len(bounded) != 2 || !bounded[0].RecordedAt.Equal(t1) || !bounded[1].RecordedAt.Equal(t2) {
		t.Fatalf("unexpected bounded weights: %+v", bounded)
	}

	user200, err := store.ListWeights(ctx, 200, nil, nil)
	if err != nil {
		t.Fatalf("ListWeights user 200: %v", err)
	}
	if len(user200) != 1 || user200[0].WeightKg != 62.0 {
		t.Fatalf("unexpected user200 weights: %+v", user200)
	}
}

func TestSaveWeightRejectsInvalidInput(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	cases := []Weight{
		{UserID: 0, WeightKg: 70},
		{UserID: 1, WeightKg: 0},
		{UserID: 1, WeightKg: -5},
		{UserID: 1, WeightKg: 500.1},
	}
	for i, tc := range cases {
		if _, err := store.SaveWeight(ctx, tc); err == nil {
			t.Errorf("case %d (%+v): expected validation error, got nil", i, tc)
		}
	}
}

func TestLatestMealAndSetMealNextTarget(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	latest, err := store.LatestMeal(ctx, 100)
	if err != nil {
		t.Fatalf("LatestMeal empty: %v", err)
	}
	if latest != nil {
		t.Fatalf("LatestMeal empty = %+v, want nil", latest)
	}

	t1 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)
	id1, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: t1, SatietyBefore: 3, SatietyAfter: 7})
	if err != nil {
		t.Fatalf("SaveMeal 1: %v", err)
	}
	id2, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: t2, SatietyBefore: 4, SatietyAfter: 8})
	if err != nil {
		t.Fatalf("SaveMeal 2: %v", err)
	}

	// Cross-user update must fail.
	if err := store.SetMealNextTarget(ctx, 200, id2, 5); err == nil {
		t.Fatal("expected error updating another user's meal")
	}
	// Out-of-range targets must fail.
	if err := store.SetMealNextTarget(ctx, 100, id2, 0); err == nil {
		t.Fatal("expected error for target=0")
	}
	if err := store.SetMealNextTarget(ctx, 100, id2, 11); err == nil {
		t.Fatal("expected error for target=11")
	}

	if err := store.SetMealNextTarget(ctx, 100, id2, 4); err != nil {
		t.Fatalf("SetMealNextTarget: %v", err)
	}

	latest, err = store.LatestMeal(ctx, 100)
	if err != nil {
		t.Fatalf("LatestMeal: %v", err)
	}
	if latest == nil || latest.ID != id2 {
		t.Fatalf("LatestMeal = %+v, want id=%d", latest, id2)
	}
	if latest.NextSatietyTarget == nil || *latest.NextSatietyTarget != 4 {
		t.Fatalf("LatestMeal.NextSatietyTarget = %v, want 4", latest.NextSatietyTarget)
	}

	meals, err := store.ListMeals(ctx, 100, nil, nil)
	if err != nil {
		t.Fatalf("ListMeals: %v", err)
	}
	if len(meals) != 2 || meals[0].ID != id1 || meals[0].NextSatietyTarget != nil {
		t.Fatalf("unexpected first meal: %+v", meals)
	}
	if meals[1].NextSatietyTarget == nil || *meals[1].NextSatietyTarget != 4 {
		t.Fatalf("unexpected second meal target: %+v", meals[1])
	}
}

func TestLegacyMealsTableMigratesNextSatietyTarget(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open legacy sqlite: %v", err)
	}
	const legacySchema = `
CREATE TABLE meals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	recorded_at INTEGER NOT NULL,
	satiety_before INTEGER NOT NULL CHECK(satiety_before BETWEEN 1 AND 10),
	satiety_after INTEGER NOT NULL CHECK(satiety_after BETWEEN 1 AND 10)
);
INSERT INTO meals (user_id, recorded_at, satiety_before, satiety_after) VALUES (42, 1700000000, 3, 8);`
	if _, err := rawDB.Exec(legacySchema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("create legacy schema: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	store, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore migration: %v", err)
	}
	defer func() { _ = store.Close() }()

	ctx := context.Background()
	latest, err := store.LatestMeal(ctx, 42)
	if err != nil {
		t.Fatalf("LatestMeal after migration: %v", err)
	}
	if latest == nil || latest.SatietyBefore != 3 || latest.NextSatietyTarget != nil {
		t.Fatalf("unexpected migrated meal: %+v", latest)
	}
	if err := store.SetMealNextTarget(ctx, 42, latest.ID, 5); err != nil {
		t.Fatalf("SetMealNextTarget after migration: %v", err)
	}
	latest, err = store.LatestMeal(ctx, 42)
	if err != nil || latest.NextSatietyTarget == nil || *latest.NextSatietyTarget != 5 {
		t.Fatalf("LatestMeal after SetMealNextTarget = %+v, err=%v", latest, err)
	}
}
