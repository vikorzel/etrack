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
	count        int
	avgBefore    float64
	avgAfter     float64
	medianBefore float64
	medianAfter  float64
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

	report := buildSatietyStatsReport(meals, localNow, msgs)
	if report == "" {
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.statsEmpty)
		return
	}
	h.sendRichMarkdownWithMainMenu(ctx, s, chatID, locale, report)
}

func computeSatietyStats(meals []storage.Meal, localNow time.Time) satietyStats {
	weekStart := localNow.AddDate(0, 0, -7)
	prevWeekStart := localNow.AddDate(0, 0, -14)
	monthStart := localNow.AddDate(0, 0, -30)

	var (
		currBefore, currAfter []int
		prevBefore, prevAfter []int
		monBefore, monAfter   []int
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

	return satietyStats{
		currentWeek: buildWindowStats(currBefore, currAfter),
		prevWeek:    buildWindowStats(prevBefore, prevAfter),
		month:       buildWindowStats(monBefore, monAfter),
	}
}

func buildWindowStats(before, after []int) satietyWindowStats {
	n := len(before)
	if n == 0 {
		return satietyWindowStats{}
	}
	var sumBefore, sumAfter int
	for i := range n {
		sumBefore += before[i]
		sumAfter += after[i]
	}
	return satietyWindowStats{
		count:        n,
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

func buildSatietyStatsReport(meals []storage.Meal, localNow time.Time, msgs localeMessages) string {
	stats := computeSatietyStats(meals, localNow)
	if stats.month.count == 0 {
		return ""
	}

	formatRow := func(period string, w satietyWindowStats) string {
		beforeCell := fmt.Sprintf("%s (%s)", formatSatietyValue(w.avgBefore), formatSatietyValue(w.medianBefore))
		afterCell := fmt.Sprintf("%s (%s)", formatSatietyValue(w.avgAfter), formatSatietyValue(w.medianAfter))
		return fmt.Sprintf("| %s | %d | %s | %s |", period, w.count, beforeCell, afterCell)
	}

	var lines []string
	if stats.currentWeek.count == 0 {
		lines = append(lines, msgs.statsNoRecentWeekNote, "")
	}

	lines = append(lines,
		msgs.statsHeader,
		"",
		fmt.Sprintf("| %s | %s | %s | %s |", msgs.statsColPeriod, msgs.statsColMeals, msgs.statsColBefore, msgs.statsColAfter),
		"| --- | ---: | ---: | ---: |",
	)

	if stats.currentWeek.count > 0 {
		lines = append(lines, formatRow(msgs.statsPeriod7d, stats.currentWeek))
		if stats.prevWeek.count > 0 {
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
