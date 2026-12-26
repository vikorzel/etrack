package export

import (
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	"meal-bot/internal/storage"
)

func TestBuildMealsCSV(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	finished1 := time.Date(2026, 11, 24, 8, 35, 30, 0, time.UTC)
	meals := []storage.Meal{
		{
			ID:            1,
			UserID:        42,
			RecordedAt:    time.Date(2026, 11, 24, 8, 15, 30, 0, time.UTC),
			FinishedAt:    &finished1,
			Backdated:     false,
			SatietyBefore: 3,
			SatietyAfter:  8,
		},
		{
			ID:            2,
			UserID:        42,
			RecordedAt:    time.Date(2026, 11, 24, 18, 0, 0, 0, time.UTC),
			FinishedAt:    nil,
			Backdated:     true,
			SatietyBefore: 6,
			SatietyAfter:  6,
		},
		{
			ID:            3,
			UserID:        42,
			RecordedAt:    time.Date(2026, 11, 24, 22, 30, 0, 0, time.UTC),
			SatietyBefore: 7,
			SatietyAfter:  5,
		},
	}

	raw, err := BuildMealsCSV(meals, nil, loc)
	if err != nil {
		t.Fatalf("BuildMealsCSV: %v", err)
	}

	records, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil {
		t.Fatalf("parse generated CSV: %v", err)
	}
	if len(records) != 4 {
		t.Fatalf("len(records) = %d, want 4", len(records))
	}

	wantHeader := []string{"id", "date", "time", "recorded_at", "satiety_before", "satiety_after", "delta", "finished_at", "backdated", "type"}
	if len(records[0]) != len(wantHeader) {
		t.Fatalf("len(header) = %d, want %d", len(records[0]), len(wantHeader))
	}
	for i, col := range wantHeader {
		if records[0][i] != col {
			t.Fatalf("header[%d] = %q, want %q", i, records[0][i], col)
		}
	}

	// Row 1: 08:15:30 UTC -> 10:15:30 +02:00, delta +5, finished_at 10:35:30+02:00, backdated 0, type meal
	if records[1][1] != "2026-11-24" || records[1][2] != "10:15:30" || records[1][6] != "5" ||
		records[1][7] != "2026-11-24T10:35:30+02:00" || records[1][8] != "0" || records[1][9] != "meal" {
		t.Fatalf("unexpected row 1: %v", records[1])
	}
	// Row 2: delta 0, finished_at empty, backdated 1, type meal
	if records[2][6] != "0" || records[2][7] != "" || records[2][8] != "1" || records[2][9] != "meal" {
		t.Fatalf("unexpected row 2: %v", records[2])
	}
	// Row 3: 22:30:00 UTC -> next local day 2026-11-25 00:30:00, delta -2, legacy finished_at empty, backdated 0, type meal
	if records[3][1] != "2026-11-25" || records[3][2] != "00:30:00" || records[3][6] != "-2" ||
		records[3][7] != "" || records[3][8] != "0" || records[3][9] != "meal" {
		t.Fatalf("unexpected row 3: %v", records[3])
	}
}

func TestBuildMealsCSVWithSnacksSortedAndSnackOnly(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)
	meals := []storage.Meal{
		{
			ID:            1,
			UserID:        42,
			RecordedAt:    time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC),
			SatietyBefore: 3,
			SatietyAfter:  8,
		},
		{
			ID:            2,
			UserID:        42,
			RecordedAt:    time.Date(2026, 11, 24, 16, 0, 0, 0, time.UTC),
			SatietyBefore: 4,
			SatietyAfter:  7,
		},
	}
	snacks := []storage.Snack{
		{
			ID:            1, // overlaps meal ID 1
			UserID:        42,
			RecordedAt:    time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC),
			SatietyBefore: 5,
			Backdated:     true,
		},
		{
			ID:            2,
			UserID:        42,
			RecordedAt:    time.Date(2026, 11, 24, 19, 30, 0, 0, time.UTC),
			SatietyBefore: 6,
			Backdated:     false,
		},
	}

	raw, err := BuildMealsCSV(meals, snacks, loc)
	if err != nil {
		t.Fatalf("BuildMealsCSV mixed: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(string(raw))).ReadAll()
	if err != nil {
		t.Fatalf("parse mixed CSV: %v", err)
	}
	if len(rows) != 5 {
		t.Fatalf("len(rows) = %d, want 5", len(rows))
	}
	// Order must be: meal 1 (08:00), snack 1 (12:00), meal 2 (16:00), snack 2 (19:30).
	if rows[1][0] != "1" || rows[1][9] != "meal" {
		t.Fatalf("row 1 = %v, want meal 1", rows[1])
	}
	if rows[2][0] != "1" || rows[2][1] != "2026-11-24" || rows[2][2] != "14:00:00" ||
		rows[2][4] != "5" || rows[2][5] != "" || rows[2][6] != "" || rows[2][7] != "" ||
		rows[2][8] != "1" || rows[2][9] != "snack" {
		t.Fatalf("row 2 = %v, want backdated snack 1 with empty after/delta/finished_at", rows[2])
	}
	if rows[3][0] != "2" || rows[3][9] != "meal" {
		t.Fatalf("row 3 = %v, want meal 2", rows[3])
	}
	if rows[4][0] != "2" || rows[4][4] != "6" || rows[4][5] != "" || rows[4][6] != "" || rows[4][7] != "" ||
		rows[4][8] != "0" || rows[4][9] != "snack" {
		t.Fatalf("row 4 = %v, want live snack 2", rows[4])
	}

	// Snack-only export.
	snackOnlyRaw, err := BuildMealsCSV(nil, snacks[:1], loc)
	if err != nil {
		t.Fatalf("BuildMealsCSV snack-only: %v", err)
	}
	snackOnlyRows, err := csv.NewReader(strings.NewReader(string(snackOnlyRaw))).ReadAll()
	if err != nil || len(snackOnlyRows) != 2 || snackOnlyRows[1][9] != "snack" {
		t.Fatalf("snack-only rows = %v, err=%v", snackOnlyRows, err)
	}
}

func TestParseDateRangeValid(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*3600)

	cases := []struct {
		input       string
		wantFrom    time.Time
		wantTo      time.Time
		wantFile    string
		wantDisplay string
	}{
		{
			input:       "01.11.2026 - 24.11.2026",
			wantFrom:    time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
			wantTo:      time.Date(2026, 11, 25, 0, 0, 0, 0, loc),
			wantFile:    "2026-11-01_to_2026-11-24",
			wantDisplay: "01.11.2026 — 24.11.2026",
		},
		{
			input:       "01.11.2026-24.11.2026",
			wantFrom:    time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
			wantTo:      time.Date(2026, 11, 25, 0, 0, 0, 0, loc),
			wantFile:    "2026-11-01_to_2026-11-24",
			wantDisplay: "01.11.2026 — 24.11.2026",
		},
		{
			input:       "2026-11-01 - 2026-11-24",
			wantFrom:    time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
			wantTo:      time.Date(2026, 11, 25, 0, 0, 0, 0, loc),
			wantFile:    "2026-11-01_to_2026-11-24",
			wantDisplay: "01.11.2026 — 24.11.2026",
		},
		{
			input:       "2026-11-01..2026-11-24",
			wantFrom:    time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
			wantTo:      time.Date(2026, 11, 25, 0, 0, 0, 0, loc),
			wantFile:    "2026-11-01_to_2026-11-24",
			wantDisplay: "01.11.2026 — 24.11.2026",
		},
		{
			input:       "01.11.2026 24.11.2026",
			wantFrom:    time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
			wantTo:      time.Date(2026, 11, 25, 0, 0, 0, 0, loc),
			wantFile:    "2026-11-01_to_2026-11-24",
			wantDisplay: "01.11.2026 — 24.11.2026",
		},
		{
			input:       "24.11.2026",
			wantFrom:    time.Date(2026, 11, 24, 0, 0, 0, 0, loc),
			wantTo:      time.Date(2026, 11, 25, 0, 0, 0, 0, loc),
			wantFile:    "2026-11-24",
			wantDisplay: "24.11.2026",
		},
		{
			input:       "  2026-11-24  ",
			wantFrom:    time.Date(2026, 11, 24, 0, 0, 0, 0, loc),
			wantTo:      time.Date(2026, 11, 25, 0, 0, 0, 0, loc),
			wantFile:    "2026-11-24",
			wantDisplay: "24.11.2026",
		},
	}

	for _, tc := range cases {
		from, to, fileLabel, displayLabel, err := ParseDateRange(tc.input, loc)
		if err != nil {
			t.Fatalf("ParseDateRange(%q) error = %v", tc.input, err)
		}
		if !from.Equal(tc.wantFrom) || !to.Equal(tc.wantTo) {
			t.Fatalf("ParseDateRange(%q) = [%v, %v), want [%v, %v)", tc.input, from, to, tc.wantFrom, tc.wantTo)
		}
		if fileLabel != tc.wantFile || displayLabel != tc.wantDisplay {
			t.Fatalf("ParseDateRange(%q) labels = (%q, %q), want (%q, %q)", tc.input, fileLabel, displayLabel, tc.wantFile, tc.wantDisplay)
		}
	}
}

func TestParseDateRangeInvalid(t *testing.T) {
	loc := time.UTC
	cases := []struct {
		input     string
		wantErr   error
		wantToken string
	}{
		{input: "", wantErr: ErrEmptyRange},
		{input: "   ", wantErr: ErrEmptyRange},
		{input: "24.11.2026 - 01.11.2026", wantErr: ErrEndBeforeStart},
		{input: "31.02.2026", wantErr: ErrInvalidStartDate, wantToken: "31.02.2026"},
		{input: "01.11.2026 - 31.02.2026", wantErr: ErrInvalidEndDate, wantToken: "31.02.2026"},
		{input: "24.11.2026 extra", wantErr: ErrInvalidRangeFormat},
		{input: "yesterday", wantErr: ErrInvalidRangeFormat},
	}
	for _, tc := range cases {
		_, _, _, _, err := ParseDateRange(tc.input, loc)
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("ParseDateRange(%q): err = %v, want errors.Is(..., %v)", tc.input, err, tc.wantErr)
			continue
		}
		if tc.wantToken != "" {
			var dateErr *InvalidDateError
			if !errors.As(err, &dateErr) || dateErr.Token != tc.wantToken {
				t.Errorf("ParseDateRange(%q): dateErr = %+v, want token %q", tc.input, dateErr, tc.wantToken)
			}
		}
	}
}
