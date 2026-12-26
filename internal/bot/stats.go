package bot

import (
	"context"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	"meal-bot/internal/storage"
)

type satietyWindowStats struct {
	mealCount    int
	snackCount   int
	avgBefore    float64
	avgAfter     float64
	medianBefore float64
	medianAfter  float64
}

func (w satietyWindowStats) hasRecords() bool {
	return w.mealCount > 0 || w.snackCount > 0
}

type satietyStats struct {
	currentWeek satietyWindowStats
	prevWeek    satietyWindowStats
	month       satietyWindowStats
}

func (h *Handler) handleStatsCommand(ctx context.Context, s Sender, chatID, userID int64, locale Locale) {
	msgs := messagesFor(locale)
	localNow := h.now().In(h.loc)
	monthStart := localNow.AddDate(0, 0, -30)

	meals, err := h.store.ListMeals(ctx, userID, &monthStart, nil)
	if err != nil {
		log.Printf("list meals for stats (user %d): %v", userID, err)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.statsDBError)
		return
	}
	snacks, err := h.store.ListSnacks(ctx, userID, &monthStart, nil)
	if err != nil {
		log.Printf("list snacks for stats (user %d): %v", userID, err)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.statsDBError)
		return
	}

	report := buildSatietyStatsReport(meals, snacks, localNow, msgs)
	if report == "" {
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.statsEmpty)
		return
	}
	h.sendRichMarkdownWithMainMenu(ctx, s, chatID, locale, report)
}

func computeSatietyStats(meals []storage.Meal, snacks []storage.Snack, localNow time.Time) satietyStats {
	weekStart := localNow.AddDate(0, 0, -7)
	prevWeekStart := localNow.AddDate(0, 0, -14)
	monthStart := localNow.AddDate(0, 0, -30)

	var (
		currBefore, currAfter []int
		prevBefore, prevAfter []int
		monBefore, monAfter   []int
		currSnacks            int
		prevSnacks            int
		monSnacks             int
	)

	for _, m := range meals {
		if m.RecordedAt.Before(monthStart) || m.RecordedAt.After(localNow) {
			continue
		}
		monBefore = append(monBefore, m.SatietyBefore)
		monAfter = append(monAfter, m.SatietyAfter)

		if !m.RecordedAt.Before(weekStart) {
			currBefore = append(currBefore, m.SatietyBefore)
			currAfter = append(currAfter, m.SatietyAfter)
		} else if !m.RecordedAt.Before(prevWeekStart) {
			prevBefore = append(prevBefore, m.SatietyBefore)
			prevAfter = append(prevAfter, m.SatietyAfter)
		}
	}

	for _, sn := range snacks {
		if sn.RecordedAt.Before(monthStart) || sn.RecordedAt.After(localNow) {
			continue
		}
		monSnacks++

		if !sn.RecordedAt.Before(weekStart) {
			currSnacks++
		} else if !sn.RecordedAt.Before(prevWeekStart) {
			prevSnacks++
		}
	}

	return satietyStats{
		currentWeek: buildWindowStats(currBefore, currAfter, currSnacks),
		prevWeek:    buildWindowStats(prevBefore, prevAfter, prevSnacks),
		month:       buildWindowStats(monBefore, monAfter, monSnacks),
	}
}

func buildWindowStats(before, after []int, snackCount int) satietyWindowStats {
	n := len(before)
	if n == 0 {
		return satietyWindowStats{snackCount: snackCount}
	}
	var sumBefore, sumAfter int
	for i := range n {
		sumBefore += before[i]
		sumAfter += after[i]
	}
	return satietyWindowStats{
		mealCount:    n,
		snackCount:   snackCount,
		avgBefore:    float64(sumBefore) / float64(n),
		avgAfter:     float64(sumAfter) / float64(n),
		medianBefore: computeMedianInt(before),
		medianAfter:  computeMedianInt(after),
	}
}

func computeMedianInt(values []int) float64 {
	n := len(values)
	if n == 0 {
		return 0
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	mid := n / 2
	if n%2 == 1 {
		return float64(sorted[mid])
	}
	return float64(sorted[mid-1]+sorted[mid]) / 2.0
}

func buildSatietyStatsReport(meals []storage.Meal, snacks []storage.Snack, localNow time.Time, msgs localeMessages) string {
	stats := computeSatietyStats(meals, snacks, localNow)
	if !stats.month.hasRecords() {
		return ""
	}

	showSnacks := stats.month.snackCount > 0

	formatRow := func(period string, w satietyWindowStats) string {
		beforeCell := "—"
		afterCell := "—"
		if w.mealCount > 0 {
			beforeCell = fmt.Sprintf("%s (%s)", formatSatietyValue(w.avgBefore), formatSatietyValue(w.medianBefore))
			afterCell = fmt.Sprintf("%s (%s)", formatSatietyValue(w.avgAfter), formatSatietyValue(w.medianAfter))
		}
		if showSnacks {
			return fmt.Sprintf("| %s | %d | %d | %s | %s |", period, w.mealCount, w.snackCount, beforeCell, afterCell)
		}
		return fmt.Sprintf("| %s | %d | %s | %s |", period, w.mealCount, beforeCell, afterCell)
	}

	var lines []string
	if !stats.currentWeek.hasRecords() {
		lines = append(lines, msgs.statsNoRecentWeekNote, "")
	}

	lines = append(lines, msgs.statsHeader, "")
	if showSnacks {
		lines = append(lines,
			fmt.Sprintf("| %s | %s | %s | %s | %s |", msgs.statsColPeriod, msgs.statsColMeals, msgs.statsColSnacks, msgs.statsColBefore, msgs.statsColAfter),
			"| --- | ---: | ---: | ---: | ---: |",
		)
	} else {
		lines = append(lines,
			fmt.Sprintf("| %s | %s | %s | %s |", msgs.statsColPeriod, msgs.statsColMeals, msgs.statsColBefore, msgs.statsColAfter),
			"| --- | ---: | ---: | ---: |",
		)
	}

	if stats.currentWeek.hasRecords() {
		lines = append(lines, formatRow(msgs.statsPeriod7d, stats.currentWeek))
		if stats.prevWeek.hasRecords() {
			lines = append(lines, formatRow(msgs.statsPeriodPrevWeek, stats.prevWeek))
		}
	}
	lines = append(lines, formatRow(msgs.statsPeriod30d, stats.month))

	return strings.Join(lines, "\n")
}

func formatSatietyValue(val float64) string {
	rounded := math.Round(val*10) / 10
	if rounded == 0 {
		return "0"
	}
	if rounded == math.Trunc(rounded) {
		return fmt.Sprintf("%.0f", rounded)
	}
	return fmt.Sprintf("%.1f", rounded)
}
