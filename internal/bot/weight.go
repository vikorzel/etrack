package bot

import (
	"context"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"meal-bot/internal/storage"
)

const (
	weightWeekTolerance       = 3 * 24 * time.Hour
	weightMonthTolerance      = 7 * 24 * time.Hour
	weightThreeMonthTolerance = 14 * 24 * time.Hour
)

func (h *Handler) handleWeightCallback(cc callbackContext, data string) {
	switch data {
	case "weight:start":
		h.setAwaitingWeight(cc.userID, true)
		cc.answer("", false)
		cc.updateMessage(cc.msgs.weightPrompt, weightCancelKeyboard(cc.locale))

	case "weight:cancel":
		h.setAwaitingWeight(cc.userID, false)
		cc.answer(cc.msgs.cbCancelled, false)
		cc.updateMessage(cc.msgs.weightCancelledText, nil)

	default:
		cc.answer(cc.msgs.cbUnknownAction, false)
	}
}

func (h *Handler) handleWeightInput(ctx context.Context, s Sender, chatID, userID int64, locale Locale, text string) {
	msgs := messagesFor(locale)
	weightKg, err := parseWeightKg(text)
	if err != nil {
		h.sendText(ctx, s, chatID, msgs.weightInvalid)
		return
	}

	now := h.now().UTC()
	newID, err := h.store.SaveWeight(ctx, storage.Weight{
		UserID:     userID,
		RecordedAt: now,
		WeightKg:   weightKg,
	})
	if err != nil {
		log.Printf("save weight for user %d: %v", userID, err)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.weightSaveError)
		return
	}

	h.setAwaitingWeight(userID, false)
	localNow := now.In(h.loc)
	confirmation := msgs.weightSavedConfirmation(localNow.Format("02.01.2006 15:04"), formatWeightKg(weightKg))

	weights, listErr := h.store.ListWeights(ctx, userID, nil, nil)
	if listErr != nil {
		log.Printf("list weights for user %d: %v", userID, listErr)
	} else {
		prior := make([]storage.Weight, 0, len(weights))
		for _, w := range weights {
			if w.ID != newID {
				prior = append(prior, w)
			}
		}
		if report := buildWeightReport(prior, localNow, weightKg, h.loc, msgs); report != "" {
			confirmation += "\n\n" + report
		}
	}

	hasRichStats := false
	monthStart := localNow.AddDate(0, 0, -30)
	meals, mealsErr := h.store.ListMeals(ctx, userID, &monthStart, nil)
	if mealsErr != nil {
		log.Printf("list meals for weight report (user %d): %v", userID, mealsErr)
	} else {
		snacks, snacksErr := h.store.ListSnacks(ctx, userID, &monthStart, nil)
		if snacksErr != nil {
			log.Printf("list snacks for weight report (user %d): %v", userID, snacksErr)
		} else if statsReport := buildSatietyStatsReport(meals, snacks, localNow, msgs); statsReport != "" {
			confirmation += "\n\n" + statsReport
			hasRichStats = true
		}
	}

	if hasRichStats {
		h.sendRichMarkdownWithMainMenu(ctx, s, chatID, locale, confirmation)
		return
	}
	h.sendTextWithMainMenu(ctx, s, chatID, locale, confirmation)
}

func buildWeightReport(prior []storage.Weight, localNow time.Time, currentKg float64, loc *time.Location, msgs localeMessages) string {
	if len(prior) == 0 {
		return ""
	}

	formatLine := func(label string, baseline storage.Weight) string {
		date := baseline.RecordedAt.In(loc).Format("02.01.2006")
		delta := formatSignedWeightDelta(currentKg - baseline.WeightKg)
		return msgs.weightReportLine(label, date, delta, formatWeightKg(baseline.WeightKg))
	}

	lines := []string{
		msgs.weightReportHeader,
		formatLine(msgs.weightPeriodPrevious, prior[len(prior)-1]),
	}

	if w, ok := closestWeightTo(prior, localNow.AddDate(0, 0, -7), weightWeekTolerance); ok {
		lines = append(lines, formatLine(msgs.weightPeriod1Week, w))
	}
	if w, ok := closestWeightTo(prior, localNow.AddDate(0, -1, 0), weightMonthTolerance); ok {
		lines = append(lines, formatLine(msgs.weightPeriod1Month, w))
	}
	if w, ok := closestWeightTo(prior, localNow.AddDate(0, -3, 0), weightThreeMonthTolerance); ok {
		lines = append(lines, formatLine(msgs.weightPeriod3Months, w))
	}
	if len(prior) > 1 {
		lines = append(lines, formatLine(msgs.weightPeriodAllTime, prior[0]))
	}

	return strings.Join(lines, "\n")
}

func closestWeightTo(weights []storage.Weight, target time.Time, maxDiff time.Duration) (storage.Weight, bool) {
	var best storage.Weight
	var bestDiff time.Duration
	found := false

	for _, w := range weights {
		diff := w.RecordedAt.Sub(target)
		if diff < 0 {
			diff = -diff
		}
		if diff > maxDiff {
			continue
		}
		if !found || diff < bestDiff {
			best = w
			bestDiff = diff
			found = true
		}
	}
	return best, found
}

func formatSignedWeightDelta(delta float64) string {
	rounded := math.Round(delta*100) / 100
	if rounded == 0 {
		return "0"
	}
	formatted := strconv.FormatFloat(rounded, 'f', -1, 64)
	if rounded > 0 {
		return "+" + formatted
	}
	return formatted
}

func parseWeightKg(raw string) (float64, error) {
	s := strings.TrimSpace(raw)
	lower := strings.ToLower(s)
	switch {
	case strings.HasSuffix(lower, "kg"):
		s = strings.TrimSpace(s[:len(s)-len("kg")])
	case strings.HasSuffix(lower, "кг"):
		s = strings.TrimSpace(s[:len(s)-len("кг")])
	}
	if s == "" {
		return 0, fmt.Errorf("empty weight")
	}

	s = strings.ReplaceAll(s, ",", ".")
	if strings.ContainsAny(s, "+-eE \t\r\n") || strings.Count(s, ".") > 1 {
		return 0, fmt.Errorf("invalid weight format %q", raw)
	}

	val, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 || val > 500 {
		return 0, fmt.Errorf("weight %q out of range (0, 500]", raw)
	}
	return val, nil
}

func formatWeightKg(weight float64) string {
	return strconv.FormatFloat(weight, 'f', -1, 64)
}
