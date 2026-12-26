package bot

import (
	"strings"
	"testing"
	"time"

	"meal-bot/internal/storage"
)

func TestSatietyStatsComputeMedian(t *testing.T) {
	tests := []struct {
		name string
		in   []int
		want float64
	}{
		{name: "empty", in: nil, want: 0},
		{name: "single", in: []int{7}, want: 7},
		{name: "odd_unsorted", in: []int{9, 2, 4}, want: 4},
		{name: "even_integer_result", in: []int{8, 3, 6, 4}, want: 5},
		{name: "even_fractional_result", in: []int{3, 4}, want: 3.5},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := computeMedianInt(tc.in); got != tc.want {
				t.Fatalf("computeMedianInt(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestSatietyStatsFormatValue(t *testing.T) {
	tests := []struct {
		name string
		in   float64
		want string
	}{
		{name: "whole_number", in: 8.0, want: "8"},
		{name: "rounds_up_to_whole_number", in: 7.96, want: "8"},
		{name: "fractional_rounds_down", in: 4.14, want: "4.1"},
		{name: "fractional_rounds_up", in: 4.15, want: "4.2"},
		{name: "half_value", in: 3.5, want: "3.5"},
		{name: "exact_zero", in: 0, want: "0"},
		{name: "negative_tiny_normalizes_to_zero", in: -0.04, want: "0"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatSatietyValue(tc.in); got != tc.want {
				t.Fatalf("formatSatietyValue(%v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSatietyStatsReportFullData(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	meals := []storage.Meal{
		// Current 7 days (3 meals):
		//   before: [2, 3, 7] -> avg = 4, median = 3
		//   after:  [7, 8, 9] -> avg = 8, median = 8
		{RecordedAt: now.AddDate(0, 0, -1), SatietyBefore: 2, SatietyAfter: 7},
		{RecordedAt: now.AddDate(0, 0, -2), SatietyBefore: 3, SatietyAfter: 8},
		{RecordedAt: now.AddDate(0, 0, -3), SatietyBefore: 7, SatietyAfter: 9},
		// Prior week (2 meals):
		//   before: [2, 5] -> avg = 3.5, median = 3.5
		//   after:  [6, 8] -> avg = 7, median = 7
		{RecordedAt: now.AddDate(0, 0, -8), SatietyBefore: 2, SatietyAfter: 6},
		{RecordedAt: now.AddDate(0, 0, -10), SatietyBefore: 5, SatietyAfter: 8},
		// Earlier in 30 days (1 meal):
		//   total 30d (6 meals):
		//   before: [2, 2, 3, 5, 6, 7] -> sum=25, avg=4.166->4.2, median=(3+5)/2=4
		//   after:  [5, 6, 7, 8, 8, 9] -> sum=43, avg=7.166->7.2, median=(7+8)/2=7.5
		{RecordedAt: now.AddDate(0, 0, -20), SatietyBefore: 6, SatietyAfter: 5},
		// Outside 30 days: must be ignored
		{RecordedAt: now.AddDate(0, 0, -35), SatietyBefore: 10, SatietyAfter: 10},
	}

	gotEN := buildSatietyStatsReport(meals, nil, now, messagesFor(LocaleEN))
	wantEN := strings.Join([]string{
		"📊 **Satiety stats**",
		"",
		"| Period | Meals | Before (med.) | After (med.) |",
		"| --- | ---: | ---: | ---: |",
		"| Last 7 days | 3 | 4 (3) | 8 (8) |",
		"| Prev. week | 2 | 3.5 (3.5) | 7 (7) |",
		"| Last 30 days | 6 | 4.2 (4) | 7.2 (7.5) |",
	}, "\n")
	if gotEN != wantEN {
		t.Fatalf("EN report mismatch:\ngot:\n%s\n\nwant:\n%s", gotEN, wantEN)
	}

	gotRU := buildSatietyStatsReport(meals, nil, now, messagesFor(LocaleRU))
	wantRU := strings.Join([]string{
		"📊 **Статистика сытости**",
		"",
		"| Период | Приёмов | До еды (мед.) | После еды (мед.) |",
		"| --- | ---: | ---: | ---: |",
		"| За 7 дней | 3 | 4 (3) | 8 (8) |",
		"| Прошлая нед. | 2 | 3.5 (3.5) | 7 (7) |",
		"| За 30 дней | 6 | 4.2 (4) | 7.2 (7.5) |",
	}, "\n")
	if gotRU != wantRU {
		t.Fatalf("RU report mismatch:\ngot:\n%s\n\nwant:\n%s", gotRU, wantRU)
	}
}

func TestSatietyStatsReportMissingPriorWeek(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	meals := []storage.Meal{
		// Current 7 days (2 meals): before avg=3.5, med=3.5; after avg=7.5, med=7.5
		{RecordedAt: now.AddDate(0, 0, -1), SatietyBefore: 3, SatietyAfter: 7},
		{RecordedAt: now.AddDate(0, 0, -2), SatietyBefore: 4, SatietyAfter: 8},
		// Older than 14 days but within 30 days:
		// 30d (3 meals): before [3,4,5] -> avg=4, med=4; after [6,7,8] -> avg=7, med=7
		{RecordedAt: now.AddDate(0, 0, -20), SatietyBefore: 5, SatietyAfter: 6},
	}

	got := buildSatietyStatsReport(meals, nil, now, messagesFor(LocaleEN))
	want := strings.Join([]string{
		"📊 **Satiety stats**",
		"",
		"| Period | Meals | Before (med.) | After (med.) |",
		"| --- | ---: | ---: | ---: |",
		"| Last 7 days | 2 | 3.5 (3.5) | 7.5 (7.5) |",
		"| Last 30 days | 3 | 4 (4) | 7 (7) |",
	}, "\n")
	if got != want {
		t.Fatalf("report mismatch:\ngot:\n%s\n\nwant:\n%s", got, want)
	}
}

func TestSatietyStatsReportMonthOnly(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	meals := []storage.Meal{
		{RecordedAt: now.AddDate(0, 0, -10), SatietyBefore: 3, SatietyAfter: 7},
		{RecordedAt: now.AddDate(0, 0, -20), SatietyBefore: 4, SatietyAfter: 8},
	}

	got := buildSatietyStatsReport(meals, nil, now, messagesFor(LocaleEN))
	want := strings.Join([]string{
		enMessages.statsNoRecentWeekNote,
		"",
		"📊 **Satiety stats**",
		"",
		"| Period | Meals | Before (med.) | After (med.) |",
		"| --- | ---: | ---: | ---: |",
		"| Last 30 days | 2 | 3.5 (3.5) | 7.5 (7.5) |",
	}, "\n")
	if got != want {
		t.Fatalf("month-only report mismatch:\ngot:\n%s\n\nwant:\n%s", got, want)
	}
}

func TestSatietyStatsReportEmpty(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	if got := buildSatietyStatsReport(nil, nil, now, messagesFor(LocaleEN)); got != "" {
		t.Fatalf("expected empty report for nil meals/snacks, got %q", got)
	}

	oldMeals := []storage.Meal{
		{RecordedAt: now.AddDate(0, 0, -31), SatietyBefore: 4, SatietyAfter: 8},
	}
	oldSnacks := []storage.Snack{
		{RecordedAt: now.AddDate(0, 0, -31), SatietyBefore: 5},
	}
	if got := buildSatietyStatsReport(oldMeals, oldSnacks, now, messagesFor(LocaleEN)); got != "" {
		t.Fatalf("expected empty report for records older than 30 days, got %q", got)
	}
}

func TestSatietyStatsReportWithSnacksENAndRU(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	meals := []storage.Meal{
		{RecordedAt: now.AddDate(0, 0, -1), SatietyBefore: 3, SatietyAfter: 8},
		{RecordedAt: now.AddDate(0, 0, -2), SatietyBefore: 5, SatietyAfter: 8},
		{RecordedAt: now.AddDate(0, 0, -9), SatietyBefore: 2, SatietyAfter: 6},
	}
	snacks := []storage.Snack{
		// Extreme snack ratings (1 and 10) must NOT affect meal averages/medians.
		{RecordedAt: now.AddDate(0, 0, -1), SatietyBefore: 1},
		{RecordedAt: now.AddDate(0, 0, -3), SatietyBefore: 10},
		{RecordedAt: now.AddDate(0, 0, -20), SatietyBefore: 10},
		// Outside 30 days: ignored.
		{RecordedAt: now.AddDate(0, 0, -35), SatietyBefore: 1},
	}

	gotEN := buildSatietyStatsReport(meals, snacks, now, messagesFor(LocaleEN))
	wantEN := strings.Join([]string{
		"📊 **Satiety stats**",
		"",
		"| Period | Meals | Snacks | Before (med.) | After (med.) |",
		"| --- | ---: | ---: | ---: | ---: |",
		"| Last 7 days | 2 | 2 | 4 (4) | 8 (8) |",
		"| Prev. week | 1 | 0 | 2 (2) | 6 (6) |",
		"| Last 30 days | 3 | 3 | 3.3 (3) | 7.3 (8) |",
	}, "\n")
	if gotEN != wantEN {
		t.Fatalf("EN report with snacks mismatch:\ngot:\n%s\n\nwant:\n%s", gotEN, wantEN)
	}

	gotRU := buildSatietyStatsReport(meals, snacks, now, messagesFor(LocaleRU))
	wantRU := strings.Join([]string{
		"📊 **Статистика сытости**",
		"",
		"| Период | Приёмов | Перекусы | До еды (мед.) | После еды (мед.) |",
		"| --- | ---: | ---: | ---: | ---: |",
		"| За 7 дней | 2 | 2 | 4 (4) | 8 (8) |",
		"| Прошлая нед. | 1 | 0 | 2 (2) | 6 (6) |",
		"| За 30 дней | 3 | 3 | 3.3 (3) | 7.3 (8) |",
	}, "\n")
	if gotRU != wantRU {
		t.Fatalf("RU report with snacks mismatch:\ngot:\n%s\n\nwant:\n%s", gotRU, wantRU)
	}
}

func TestSatietyStatsReportHidesSnacksColumnWhenOnlyOlderThan30Days(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	meals := []storage.Meal{
		{RecordedAt: now.AddDate(0, 0, -1), SatietyBefore: 4, SatietyAfter: 8},
	}
	snacks := []storage.Snack{
		{RecordedAt: now.AddDate(0, 0, -31), SatietyBefore: 5},
	}
	got := buildSatietyStatsReport(meals, snacks, now, messagesFor(LocaleEN))
	if strings.Contains(got, "Snacks") {
		t.Fatalf("expected 4-column table without Snacks column, got:\n%s", got)
	}
}

func TestSatietyStatsReportSnackOnlyPeriods(t *testing.T) {
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	// Current week has only snacks, prior week has only snacks, 30d has only snacks.
	snacks := []storage.Snack{
		{RecordedAt: now.AddDate(0, 0, -1), SatietyBefore: 4},
		{RecordedAt: now.AddDate(0, 0, -2), SatietyBefore: 5},
		{RecordedAt: now.AddDate(0, 0, -10), SatietyBefore: 3},
	}
	got := buildSatietyStatsReport(nil, snacks, now, messagesFor(LocaleEN))
	want := strings.Join([]string{
		"📊 **Satiety stats**",
		"",
		"| Period | Meals | Snacks | Before (med.) | After (med.) |",
		"| --- | ---: | ---: | ---: | ---: |",
		"| Last 7 days | 0 | 2 | — | — |",
		"| Prev. week | 0 | 1 | — | — |",
		"| Last 30 days | 0 | 3 | — | — |",
	}, "\n")
	if got != want {
		t.Fatalf("snack-only report mismatch:\ngot:\n%s\n\nwant:\n%s", got, want)
	}

	// No records in last 7 days, only a snack in [now-30d, now-7d) -> note + 30d row.
	monthSnackOnly := []storage.Snack{
		{RecordedAt: now.AddDate(0, 0, -20), SatietyBefore: 5},
	}
	gotMonth := buildSatietyStatsReport(nil, monthSnackOnly, now, messagesFor(LocaleEN))
	wantMonth := strings.Join([]string{
		enMessages.statsNoRecentWeekNote,
		"",
		"📊 **Satiety stats**",
		"",
		"| Period | Meals | Snacks | Before (med.) | After (med.) |",
		"| --- | ---: | ---: | ---: | ---: |",
		"| Last 30 days | 0 | 1 | — | — |",
	}, "\n")
	if gotMonth != wantMonth {
		t.Fatalf("month snack-only report mismatch:\ngot:\n%s\n\nwant:\n%s", gotMonth, wantMonth)
	}
}
