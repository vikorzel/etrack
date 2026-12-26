package storage

import (
	"context"
	"database/sql"
	"errors"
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
	if latest.FinishedAt != nil || latest.Backdated {
		t.Fatalf("legacy migrated meal should have nil FinishedAt and Backdated=false, got %+v", latest)
	}

	var userVersion int
	if err := store.db.QueryRow(`PRAGMA user_version`).Scan(&userVersion); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if userVersion != 3 {
		t.Fatalf("user_version = %d, want 3", userVersion)
	}
}

func TestMealFinishedAtAndBackdatedRoundTrip(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	t1 := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	f1 := t1.Add(22 * time.Minute)
	t2 := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	if _, err := store.SaveMeal(ctx, Meal{
		UserID:        100,
		RecordedAt:    t1,
		FinishedAt:    &f1,
		Backdated:     false,
		SatietyBefore: 3,
		SatietyAfter:  8,
	}); err != nil {
		t.Fatalf("SaveMeal live: %v", err)
	}
	if _, err := store.SaveMeal(ctx, Meal{
		UserID:        100,
		RecordedAt:    t2,
		FinishedAt:    nil,
		Backdated:     true,
		SatietyBefore: 4,
		SatietyAfter:  7,
	}); err != nil {
		t.Fatalf("SaveMeal backdated: %v", err)
	}

	meals, err := store.ListMeals(ctx, 100, nil, nil)
	if err != nil {
		t.Fatalf("ListMeals: %v", err)
	}
	if len(meals) != 2 {
		t.Fatalf("len(meals) = %d, want 2", len(meals))
	}
	if meals[0].FinishedAt == nil || !meals[0].FinishedAt.Equal(f1) || meals[0].Backdated {
		t.Fatalf("unexpected live meal: %+v", meals[0])
	}
	if meals[1].FinishedAt != nil || !meals[1].Backdated {
		t.Fatalf("unexpected backdated meal: %+v", meals[1])
	}

	latest, err := store.LatestMeal(ctx, 100)
	if err != nil {
		t.Fatalf("LatestMeal: %v", err)
	}
	if latest == nil || latest.FinishedAt != nil || !latest.Backdated {
		t.Fatalf("unexpected latest meal: %+v", latest)
	}
}

func TestPendingMealsLifecycleAndAtomicCompletion(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	base := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	// First pending meal for user 100.
	p1, err := store.CreatePendingMeal(ctx, PendingMeal{
		UserID:        100,
		ChatID:        100,
		Locale:        "ru",
		StartedAt:     base,
		SatietyBefore: 3,
		RemindAt:      base.Add(20 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreatePendingMeal p1: %v", err)
	}

	// Second pending meal for user 100 silently supersedes p1 without deleting it.
	p2, err := store.CreatePendingMeal(ctx, PendingMeal{
		UserID:        100,
		ChatID:        100,
		Locale:        "ru",
		StartedAt:     base.Add(5 * time.Minute),
		SatietyBefore: 4,
		RemindAt:      base.Add(25 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreatePendingMeal p2: %v", err)
	}

	got1, err := store.GetPendingMeal(ctx, 100, p1)
	if err != nil || got1 == nil || got1.Status != PendingStatusSuperseded {
		t.Fatalf("p1 after supersede = %+v, err=%v; want status=superseded", got1, err)
	}
	got2, err := store.GetPendingMeal(ctx, 100, p2)
	if err != nil || got2 == nil || got2.Status != PendingStatusPending || got2.Locale != "ru" {
		t.Fatalf("p2 = %+v, err=%v; want status=pending locale=ru", got2, err)
	}

	// Attempting to complete superseded p1 returns ErrPendingMealExpired.
	if _, _, _, err := store.CompletePendingMeal(ctx, 100, p1, 7, base.Add(10*time.Minute), base.Add(-3*time.Hour)); !errors.Is(err, ErrPendingMealExpired) {
		t.Fatalf("CompletePendingMeal(superseded) err = %v, want ErrPendingMealExpired", err)
	}

	// Due reminders check: before remind_at -> empty; at remind_at -> returns p2.
	due, err := store.ListDuePendingMeals(ctx, base.Add(24*time.Minute))
	if err != nil || len(due) != 0 {
		t.Fatalf("ListDuePendingMeals before due = %+v, %v; want empty", due, err)
	}
	due, err = store.ListDuePendingMeals(ctx, base.Add(25*time.Minute))
	if err != nil || len(due) != 1 || due[0].ID != p2 {
		t.Fatalf("ListDuePendingMeals at due = %+v, %v; want [p2]", due, err)
	}

	// Mark reminded -> no longer returned by ListDuePendingMeals.
	if err := store.MarkPendingMealReminded(ctx, p2, base.Add(25*time.Minute)); err != nil {
		t.Fatalf("MarkPendingMealReminded: %v", err)
	}
	due, err = store.ListDuePendingMeals(ctx, base.Add(26*time.Minute))
	if err != nil || len(due) != 0 {
		t.Fatalf("ListDuePendingMeals after reminded = %+v, %v; want empty", due, err)
	}

	// Atomic completion of p2 inserts meal with recorded_at=started_at, finished_at=now, backdated=0.
	finishTime := base.Add(27 * time.Minute)
	mealID, startedAt, before, err := store.CompletePendingMeal(ctx, 100, p2, 8, finishTime, finishTime.Add(-3*time.Hour))
	if err != nil {
		t.Fatalf("CompletePendingMeal(p2): %v", err)
	}
	if mealID <= 0 || !startedAt.Equal(base.Add(5*time.Minute)) || before != 4 {
		t.Fatalf("CompletePendingMeal returned (%d, %v, %d)", mealID, startedAt, before)
	}

	// Double-tap on p2 returns ErrPendingMealAlreadyCompleted and does not insert a duplicate meal.
	if _, _, _, err := store.CompletePendingMeal(ctx, 100, p2, 9, finishTime.Add(time.Second), finishTime.Add(-3*time.Hour)); !errors.Is(err, ErrPendingMealAlreadyCompleted) {
		t.Fatalf("second CompletePendingMeal(p2) err = %v, want ErrPendingMealAlreadyCompleted", err)
	}

	meals, err := store.ListMeals(ctx, 100, nil, nil)
	if err != nil || len(meals) != 1 {
		t.Fatalf("ListMeals after completion = %+v, %v; want 1 meal", meals, err)
	}
	if !meals[0].RecordedAt.Equal(base.Add(5*time.Minute)) || meals[0].FinishedAt == nil || !meals[0].FinishedAt.Equal(finishTime) || meals[0].Backdated {
		t.Fatalf("unexpected completed meal row: %+v", meals[0])
	}
}

func TestPendingMealsExpirationAndCancel(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	base := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	pExpire, err := store.CreatePendingMeal(ctx, PendingMeal{
		UserID:        100,
		ChatID:        100,
		Locale:        "en",
		StartedAt:     base,
		SatietyBefore: 2,
		RemindAt:      base.Add(20 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreatePendingMeal pExpire: %v", err)
	}

	pCancel, err := store.CreatePendingMeal(ctx, PendingMeal{
		UserID:        200,
		ChatID:        200,
		Locale:        "en",
		StartedAt:     base.Add(10 * time.Minute),
		SatietyBefore: 3,
		RemindAt:      base.Add(30 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreatePendingMeal pCancel: %v", err)
	}

	// Cancel pCancel -> transitions to superseded without deleting row.
	if err := store.CancelPendingMeal(ctx, 200, pCancel); err != nil {
		t.Fatalf("CancelPendingMeal: %v", err)
	}
	gotCancel, err := store.GetPendingMeal(ctx, 200, pCancel)
	if err != nil || gotCancel == nil || gotCancel.Status != PendingStatusSuperseded {
		t.Fatalf("pCancel after cancel = %+v, %v; want superseded", gotCancel, err)
	}

	// ExpirePendingMeals at base + 3h expires pExpire.
	affected, err := store.ExpirePendingMeals(ctx, base)
	if err != nil || affected != 1 {
		t.Fatalf("ExpirePendingMeals = %d, %v; want 1, nil", affected, err)
	}
	gotExpire, err := store.GetPendingMeal(ctx, 100, pExpire)
	if err != nil || gotExpire == nil || gotExpire.Status != PendingStatusExpired {
		t.Fatalf("pExpire after expire = %+v, %v; want expired", gotExpire, err)
	}

	// Completing an expired row returns ErrPendingMealExpired.
	if _, _, _, err := store.CompletePendingMeal(ctx, 100, pExpire, 7, base.Add(4*time.Hour), base.Add(time.Hour)); !errors.Is(err, ErrPendingMealExpired) {
		t.Fatalf("CompletePendingMeal(expired) err = %v, want ErrPendingMealExpired", err)
	}

	// Completing a still-pending row past the 3-hour cutoff transitions it to expired on the spot.
	pStale, err := store.CreatePendingMeal(ctx, PendingMeal{
		UserID:        300,
		ChatID:        300,
		Locale:        "en",
		StartedAt:     base,
		SatietyBefore: 4,
		RemindAt:      base.Add(20 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreatePendingMeal pStale: %v", err)
	}
	if _, _, _, err := store.CompletePendingMeal(ctx, 300, pStale, 8, base.Add(3*time.Hour), base); !errors.Is(err, ErrPendingMealExpired) {
		t.Fatalf("CompletePendingMeal(stale) err = %v, want ErrPendingMealExpired", err)
	}
	gotStale, err := store.GetPendingMeal(ctx, 300, pStale)
	if err != nil || gotStale == nil || gotStale.Status != PendingStatusExpired {
		t.Fatalf("pStale after stale completion attempt = %+v, %v; want expired", gotStale, err)
	}
}

func TestGetListUpdateDeleteMealsAndIsolation(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	finished := base.Add(25 * time.Minute)
	target := 4

	var ids []int64
	for i := 0; i < 7; i++ {
		meal := Meal{
			UserID:        100,
			RecordedAt:    base.Add(time.Duration(i) * time.Hour),
			SatietyBefore: 2 + (i % 4),
			SatietyAfter:  7 + (i % 3),
		}
		if i == 0 {
			meal.FinishedAt = &finished
			meal.Backdated = true
			meal.NextSatietyTarget = &target
		}
		id, err := store.SaveMeal(ctx, meal)
		if err != nil {
			t.Fatalf("SaveMeal %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	otherID, err := store.SaveMeal(ctx, Meal{
		UserID:        200,
		RecordedAt:    base.Add(10 * time.Hour),
		SatietyBefore: 3,
		SatietyAfter:  8,
	})
	if err != nil {
		t.Fatalf("SaveMeal user 200: %v", err)
	}

	// ListRecentMeals: newest first, paginated.
	page1, total, err := store.ListRecentMeals(ctx, 100, 5, 0)
	if err != nil {
		t.Fatalf("ListRecentMeals page 1: %v", err)
	}
	if total != 7 || len(page1) != 5 {
		t.Fatalf("page1 len=%d total=%d; want 5, 7", len(page1), total)
	}
	if page1[0].ID != ids[6] || page1[4].ID != ids[2] {
		t.Fatalf("page1 order mismatch: got first=%d last=%d, want %d..%d", page1[0].ID, page1[4].ID, ids[6], ids[2])
	}

	page2, total, err := store.ListRecentMeals(ctx, 100, 5, 5)
	if err != nil {
		t.Fatalf("ListRecentMeals page 2: %v", err)
	}
	if total != 7 || len(page2) != 2 {
		t.Fatalf("page2 len=%d total=%d; want 2, 7", len(page2), total)
	}
	if page2[0].ID != ids[1] || page2[1].ID != ids[0] {
		t.Fatalf("page2 order mismatch: got %+v", page2)
	}

	// Out-of-bounds offset returns empty slice with accurate total.
	page3, total, err := store.ListRecentMeals(ctx, 100, 5, 10)
	if err != nil || total != 7 || len(page3) != 0 {
		t.Fatalf("page3 = len=%d total=%d err=%v; want 0, 7, nil", len(page3), total, err)
	}

	// GetMeal respects user isolation.
	got, err := store.GetMeal(ctx, 100, ids[0])
	if err != nil || got == nil {
		t.Fatalf("GetMeal own = %+v, %v", got, err)
	}
	if got.FinishedAt == nil || !got.FinishedAt.Equal(finished) || !got.Backdated || got.NextSatietyTarget == nil || *got.NextSatietyTarget != target {
		t.Fatalf("GetMeal metadata mismatch: %+v", got)
	}
	crossGet, err := store.GetMeal(ctx, 100, otherID)
	if err != nil || crossGet != nil {
		t.Fatalf("GetMeal cross-user = %+v, %v; want nil, nil", crossGet, err)
	}

	// UpdateMeal modifies recorded_at, satiety_before, satiety_after and preserves other metadata.
	newTime := base.Add(45 * time.Minute)
	if err := store.UpdateMeal(ctx, Meal{
		ID:            ids[0],
		UserID:        100,
		RecordedAt:    newTime,
		SatietyBefore: 5,
		SatietyAfter:  9,
	}); err != nil {
		t.Fatalf("UpdateMeal: %v", err)
	}
	updated, err := store.GetMeal(ctx, 100, ids[0])
	if err != nil || updated == nil {
		t.Fatalf("GetMeal after update = %+v, %v", updated, err)
	}
	if !updated.RecordedAt.Equal(newTime) || updated.SatietyBefore != 5 || updated.SatietyAfter != 9 {
		t.Fatalf("updated fields mismatch: %+v", updated)
	}
	if updated.FinishedAt == nil || !updated.FinishedAt.Equal(finished) || !updated.Backdated || updated.NextSatietyTarget == nil || *updated.NextSatietyTarget != target {
		t.Fatalf("UpdateMeal did not preserve metadata: %+v", updated)
	}

	// Cross-user update and invalid satiety are rejected.
	if err := store.UpdateMeal(ctx, Meal{
		ID:            otherID,
		UserID:        100,
		RecordedAt:    newTime,
		SatietyBefore: 5,
		SatietyAfter:  8,
	}); !errors.Is(err, ErrMealNotFound) {
		t.Fatalf("cross-user UpdateMeal err = %v, want ErrMealNotFound", err)
	}
	if err := store.UpdateMeal(ctx, Meal{
		ID:            ids[0],
		UserID:        100,
		RecordedAt:    newTime,
		SatietyBefore: 0,
		SatietyAfter:  8,
	}); err == nil {
		t.Fatal("expected validation error for satiety_before=0")
	}

	// Cross-user delete returns ErrMealNotFound and keeps user 200's meal intact.
	if err := store.DeleteMeal(ctx, 100, otherID); !errors.Is(err, ErrMealNotFound) {
		t.Fatalf("cross-user DeleteMeal err = %v, want ErrMealNotFound", err)
	}
	otherStillThere, err := store.GetMeal(ctx, 200, otherID)
	if err != nil || otherStillThere == nil {
		t.Fatalf("user 200 meal should still exist: %+v, %v", otherStillThere, err)
	}

	// Owning user delete succeeds and second delete returns ErrMealNotFound.
	if err := store.DeleteMeal(ctx, 100, ids[6]); err != nil {
		t.Fatalf("DeleteMeal own: %v", err)
	}
	if err := store.DeleteMeal(ctx, 100, ids[6]); !errors.Is(err, ErrMealNotFound) {
		t.Fatalf("DeleteMeal duplicate err = %v, want ErrMealNotFound", err)
	}
	deleted, err := store.GetMeal(ctx, 100, ids[6])
	if err != nil || deleted != nil {
		t.Fatalf("GetMeal after delete = %+v, %v; want nil, nil", deleted, err)
	}
	count, err := store.CountMeals(ctx, 100)
	if err != nil || count != 6 {
		t.Fatalf("CountMeals after delete = %d, %v; want 6, nil", count, err)
	}
}

func TestFreshAndV2UpgradeToV3Migration(t *testing.T) {
	// Fresh database must be at user_version 3.
	fresh := openTestStore(t)
	var freshVersion int
	if err := fresh.db.QueryRow(`PRAGMA user_version`).Scan(&freshVersion); err != nil {
		t.Fatalf("read fresh user_version: %v", err)
	}
	if freshVersion != 3 {
		t.Fatalf("fresh user_version = %d, want 3", freshVersion)
	}

	// Build a v2 database with existing meal, pending meal, and weight.
	dbPath := filepath.Join(t.TempDir(), "v2.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open v2 sqlite: %v", err)
	}
	if err := migrateToV1(rawDB); err != nil {
		_ = rawDB.Close()
		t.Fatalf("migrateToV1: %v", err)
	}
	if err := migrateToV2(rawDB); err != nil {
		_ = rawDB.Close()
		t.Fatalf("migrateToV2: %v", err)
	}
	const seedV2 = `
INSERT INTO meals (user_id, recorded_at, finished_at, backdated, satiety_before, satiety_after, next_satiety_target)
VALUES (42, 1700000000, 1700001200, 0, 3, 8, 4);
INSERT INTO weights (user_id, recorded_at, weight_kg)
VALUES (42, 1700002000, 72.5);
INSERT INTO pending_meals (user_id, chat_id, locale, started_at, satiety_before, remind_at, reminded_at, status)
VALUES (42, 42, 'en', 1700003000, 4, 1700004200, NULL, 'pending');`
	if _, err := rawDB.Exec(seedV2); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed v2 db: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close v2 db: %v", err)
	}

	store, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore upgrade from v2: %v", err)
	}
	defer func() { _ = store.Close() }()

	var v int
	if err := store.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatalf("read upgraded user_version: %v", err)
	}
	if v != 3 {
		t.Fatalf("upgraded user_version = %d, want 3", v)
	}

	ctx := context.Background()
	meals, err := store.ListMeals(ctx, 42, nil, nil)
	if err != nil || len(meals) != 1 || meals[0].SatietyBefore != 3 || meals[0].SatietyAfter != 8 {
		t.Fatalf("meals after v2->v3 upgrade = %+v, err=%v", meals, err)
	}
	weights, err := store.ListWeights(ctx, 42, nil, nil)
	if err != nil || len(weights) != 1 || weights[0].WeightKg != 72.5 {
		t.Fatalf("weights after v2->v3 upgrade = %+v, err=%v", weights, err)
	}
	pm, err := store.GetPendingMeal(ctx, 42, 1)
	if err != nil || pm == nil || pm.Status != PendingStatusPending {
		t.Fatalf("pending meal after v2->v3 upgrade = %+v, err=%v", pm, err)
	}
	snackID, err := store.SaveSnack(ctx, Snack{
		UserID:        42,
		RecordedAt:    time.Unix(1700005000, 0).UTC(),
		SatietyBefore: 5,
		Backdated:     true,
	})
	if err != nil || snackID <= 0 {
		t.Fatalf("SaveSnack on upgraded db = %d, %v", snackID, err)
	}
}

func TestSnackCRUDValidationAndIsolation(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	// Validation on SaveSnack.
	for i, bad := range []Snack{
		{UserID: 0, SatietyBefore: 5},
		{UserID: 100, SatietyBefore: 0},
		{UserID: 100, SatietyBefore: 11},
	} {
		if _, err := store.SaveSnack(ctx, bad); err == nil {
			t.Errorf("SaveSnack invalid case %d (%+v): expected error, got nil", i, bad)
		}
	}

	t1 := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)

	id1, err := store.SaveSnack(ctx, Snack{UserID: 100, RecordedAt: t1, SatietyBefore: 4, Backdated: true})
	if err != nil {
		t.Fatalf("SaveSnack 1: %v", err)
	}
	id2, err := store.SaveSnack(ctx, Snack{UserID: 100, RecordedAt: t2, SatietyBefore: 5, Backdated: false})
	if err != nil {
		t.Fatalf("SaveSnack 2: %v", err)
	}
	if _, err := store.SaveSnack(ctx, Snack{UserID: 100, RecordedAt: t3, SatietyBefore: 6}); err != nil {
		t.Fatalf("SaveSnack 3: %v", err)
	}
	otherID, err := store.SaveSnack(ctx, Snack{UserID: 200, RecordedAt: t2, SatietyBefore: 3})
	if err != nil {
		t.Fatalf("SaveSnack user 200: %v", err)
	}

	// ListSnacks bounds and isolation.
	all100, err := store.ListSnacks(ctx, 100, nil, nil)
	if err != nil || len(all100) != 3 {
		t.Fatalf("ListSnacks(100) = %+v, %v; want 3", all100, err)
	}
	bounded, err := store.ListSnacks(ctx, 100, &t1, &t3)
	if err != nil || len(bounded) != 2 || bounded[0].ID != id1 || bounded[1].ID != id2 {
		t.Fatalf("ListSnacks bounded = %+v, %v; want [id1, id2]", bounded, err)
	}
	all200, err := store.ListSnacks(ctx, 200, nil, nil)
	if err != nil || len(all200) != 1 || all200[0].ID != otherID {
		t.Fatalf("ListSnacks(200) = %+v, %v; want [otherID]", all200, err)
	}

	// GetSnack own and cross-user.
	got, err := store.GetSnack(ctx, 100, id1)
	if err != nil || got == nil || !got.Backdated || got.SatietyBefore != 4 || !got.RecordedAt.Equal(t1) {
		t.Fatalf("GetSnack own = %+v, %v", got, err)
	}
	if cross, err := store.GetSnack(ctx, 100, otherID); err != nil || cross != nil {
		t.Fatalf("GetSnack cross-user = %+v, %v; want nil, nil", cross, err)
	}

	// UpdateSnack preserves backdated and enforces ownership + validation.
	newTime := t1.Add(30 * time.Minute)
	if err := store.UpdateSnack(ctx, Snack{ID: id1, UserID: 100, RecordedAt: newTime, SatietyBefore: 7}); err != nil {
		t.Fatalf("UpdateSnack own: %v", err)
	}
	updated, err := store.GetSnack(ctx, 100, id1)
	if err != nil || updated == nil || !updated.RecordedAt.Equal(newTime) || updated.SatietyBefore != 7 || !updated.Backdated {
		t.Fatalf("GetSnack after update = %+v, %v", updated, err)
	}
	if err := store.UpdateSnack(ctx, Snack{ID: otherID, UserID: 100, RecordedAt: newTime, SatietyBefore: 5}); !errors.Is(err, ErrSnackNotFound) {
		t.Fatalf("cross-user UpdateSnack err = %v, want ErrSnackNotFound", err)
	}
	if err := store.UpdateSnack(ctx, Snack{ID: id1, UserID: 100, RecordedAt: newTime, SatietyBefore: 0}); err == nil {
		t.Fatal("expected UpdateSnack error for satiety_before=0")
	}
	if err := store.UpdateSnack(ctx, Snack{ID: id1, UserID: 100, SatietyBefore: 5}); err == nil {
		t.Fatal("expected UpdateSnack error for zero recorded_at")
	}

	// DeleteSnack cross-user vs own.
	if err := store.DeleteSnack(ctx, 100, otherID); !errors.Is(err, ErrSnackNotFound) {
		t.Fatalf("cross-user DeleteSnack err = %v, want ErrSnackNotFound", err)
	}
	if otherStill, err := store.GetSnack(ctx, 200, otherID); err != nil || otherStill == nil {
		t.Fatalf("user 200 snack should still exist: %+v, %v", otherStill, err)
	}
	if err := store.DeleteSnack(ctx, 100, id2); err != nil {
		t.Fatalf("DeleteSnack own: %v", err)
	}
	if err := store.DeleteSnack(ctx, 100, id2); !errors.Is(err, ErrSnackNotFound) {
		t.Fatalf("duplicate DeleteSnack err = %v, want ErrSnackNotFound", err)
	}
}

func TestListRecentHistoryMixedOrderingAndPagination(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	base := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)

	// Interleave 4 meals and 3 snacks for user 100, including one timestamp tie between a meal and a snack.
	m1, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: base, SatietyBefore: 3, SatietyAfter: 7})
	if err != nil {
		t.Fatalf("SaveMeal m1: %v", err)
	}
	s1, err := store.SaveSnack(ctx, Snack{UserID: 100, RecordedAt: base.Add(1 * time.Hour), SatietyBefore: 4})
	if err != nil {
		t.Fatalf("SaveSnack s1: %v", err)
	}
	m2, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: base.Add(2 * time.Hour), SatietyBefore: 2, SatietyAfter: 8})
	if err != nil {
		t.Fatalf("SaveMeal m2: %v", err)
	}
	// Tie at +2h: meal comes before snack (kind ASC).
	s2, err := store.SaveSnack(ctx, Snack{UserID: 100, RecordedAt: base.Add(2 * time.Hour), SatietyBefore: 5})
	if err != nil {
		t.Fatalf("SaveSnack s2: %v", err)
	}
	m3, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: base.Add(3 * time.Hour), SatietyBefore: 3, SatietyAfter: 8})
	if err != nil {
		t.Fatalf("SaveMeal m3: %v", err)
	}
	s3, err := store.SaveSnack(ctx, Snack{UserID: 100, RecordedAt: base.Add(4 * time.Hour), SatietyBefore: 6})
	if err != nil {
		t.Fatalf("SaveSnack s3: %v", err)
	}
	m4, err := store.SaveMeal(ctx, Meal{UserID: 100, RecordedAt: base.Add(5 * time.Hour), SatietyBefore: 4, SatietyAfter: 9})
	if err != nil {
		t.Fatalf("SaveMeal m4: %v", err)
	}
	// Another user's records must not appear.
	if _, err := store.SaveSnack(ctx, Snack{UserID: 200, RecordedAt: base.Add(6 * time.Hour), SatietyBefore: 5}); err != nil {
		t.Fatalf("SaveSnack user 200: %v", err)
	}

	page1, total, err := store.ListRecentHistory(ctx, 100, 5, 0)
	if err != nil {
		t.Fatalf("ListRecentHistory page 1: %v", err)
	}
	if total != 7 || len(page1) != 5 {
		t.Fatalf("page1 len=%d total=%d; want 5, 7", len(page1), total)
	}

	type wantKey struct {
		kind RecordKind
		id   int64
	}
	wantP1 := []wantKey{
		{RecordKindMeal, m4},
		{RecordKindSnack, s3},
		{RecordKindMeal, m3},
		{RecordKindMeal, m2},
		{RecordKindSnack, s2},
	}
	for i, w := range wantP1 {
		if page1[i].Kind != w.kind || page1[i].ID != w.id {
			t.Fatalf("page1[%d] = (%s, %d), want (%s, %d)", i, page1[i].Kind, page1[i].ID, w.kind, w.id)
		}
	}

	page2, total, err := store.ListRecentHistory(ctx, 100, 5, 5)
	if err != nil {
		t.Fatalf("ListRecentHistory page 2: %v", err)
	}
	if total != 7 || len(page2) != 2 {
		t.Fatalf("page2 len=%d total=%d; want 2, 7", len(page2), total)
	}
	wantP2 := []wantKey{
		{RecordKindSnack, s1},
		{RecordKindMeal, m1},
	}
	for i, w := range wantP2 {
		if page2[i].Kind != w.kind || page2[i].ID != w.id {
			t.Fatalf("page2[%d] = (%s, %d), want (%s, %d)", i, page2[i].Kind, page2[i].ID, w.kind, w.id)
		}
	}

	// Out-of-bounds offset returns empty slice with accurate total.
	page3, total, err := store.ListRecentHistory(ctx, 100, 5, 10)
	if err != nil || total != 7 || len(page3) != 0 {
		t.Fatalf("page3 = len=%d total=%d err=%v; want 0, 7, nil", len(page3), total, err)
	}
}

func TestSnacksDoNotAffectMealCountersOrLatestMeal(t *testing.T) {
	store := openTestStore(t)
	ctx := context.Background()

	base := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	target := 4
	mealID, err := store.SaveMeal(ctx, Meal{
		UserID:            100,
		RecordedAt:        base,
		SatietyBefore:     3,
		SatietyAfter:      8,
		NextSatietyTarget: &target,
	})
	if err != nil {
		t.Fatalf("SaveMeal: %v", err)
	}
	if _, err := store.SaveWeight(ctx, Weight{
		UserID:     100,
		RecordedAt: base.Add(-1 * time.Hour),
		WeightKg:   70.0,
	}); err != nil {
		t.Fatalf("SaveWeight: %v", err)
	}

	// Save snacks after the meal and after the weight.
	for i := 1; i <= 5; i++ {
		if _, err := store.SaveSnack(ctx, Snack{
			UserID:        100,
			RecordedAt:    base.Add(time.Duration(i) * time.Hour),
			SatietyBefore: 4,
		}); err != nil {
			t.Fatalf("SaveSnack #%d: %v", i, err)
		}
	}

	if count, err := store.CountMeals(ctx, 100); err != nil || count != 1 {
		t.Fatalf("CountMeals = %d, %v; want 1, nil", count, err)
	}
	if sinceWeight, err := store.CountMealsSinceLastWeight(ctx, 100); err != nil || sinceWeight != 1 {
		t.Fatalf("CountMealsSinceLastWeight = %d, %v; want 1, nil", sinceWeight, err)
	}
	latest, err := store.LatestMeal(ctx, 100)
	if err != nil || latest == nil || latest.ID != mealID || latest.NextSatietyTarget == nil || *latest.NextSatietyTarget != target {
		t.Fatalf("LatestMeal = %+v, %v; want meal %d with target %d", latest, err, mealID, target)
	}
}

