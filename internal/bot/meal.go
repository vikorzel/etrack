package bot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"meal-bot/internal/storage"
)

// nextMealTargetMinRecords is the minimum number of meal records a user must exceed
// before the bot asks for their desired satiety level for the next meal.
const nextMealTargetMinRecords = 20

func (h *Handler) handleMealCallback(cc callbackContext, data string) {
	switch {
	case strings.HasPrefix(data, "meal:before:"):
		h.startPendingMealCallback(cc, strings.TrimPrefix(data, "meal:before:"))

	case strings.HasPrefix(data, "meal:pending:now:"):
		h.promptPendingAfterCallback(cc, strings.TrimPrefix(data, "meal:pending:now:"))

	case strings.HasPrefix(data, "meal:pending:after:"):
		h.completePendingMealCallback(cc, strings.TrimPrefix(data, "meal:pending:after:"))

	case strings.HasPrefix(data, "meal:pending:cancel:"):
		h.cancelPendingMealCallback(cc, strings.TrimPrefix(data, "meal:pending:cancel:"))

	case data == "meal:backdate:menu":
		h.setAwaitingBackdateTime(cc.userID, "")
		cc.answer("", false)
		cc.updateMessage(cc.msgs.backdateChooseTime, backdateMenuKeyboard(cc.locale))

	case strings.HasPrefix(data, "meal:backdate:offset:"):
		h.backdateOffsetCallback(cc, strings.TrimPrefix(data, "meal:backdate:offset:"))

	case data == "meal:backdate:custom":
		h.setAwaitingBackdateTime(cc.userID, storage.RecordKindMeal)
		cc.answer("", false)
		cc.updateMessage(cc.msgs.backdateCustomPrompt, nil)

	case strings.HasPrefix(data, "meal:bd:before:"):
		h.backdatedBeforeCallback(cc, strings.TrimPrefix(data, "meal:bd:before:"))

	case strings.HasPrefix(data, "meal:bd:back:"):
		h.backdatedBackCallback(cc, strings.TrimPrefix(data, "meal:bd:back:"))

	case strings.HasPrefix(data, "meal:bd:after:"):
		h.saveBackdatedMealCallback(cc, strings.TrimPrefix(data, "meal:bd:after:"))

	case data == "meal:back":
		h.setAwaitingBackdateTime(cc.userID, "")
		cc.answer("", false)
		cc.updateMessage(cc.msgs.stepBeforeText, satietyBeforeKeyboard(cc.locale))

	case strings.HasPrefix(data, "meal:after:"):
		h.saveMealCallback(cc, strings.TrimPrefix(data, "meal:after:"))

	case data == "meal:target:skip":
		cc.answer(cc.msgs.cbSkipped, false)
		cc.updateMessage(cc.msgs.nextTargetSkipped, nil)

	case strings.HasPrefix(data, "meal:target:"):
		h.saveNextTargetCallback(cc, strings.TrimPrefix(data, "meal:target:"))

	case data == "meal:cancel":
		h.setAwaitingBackdateTime(cc.userID, "")
		cc.answer(cc.msgs.cbCancelled, false)
		cc.updateMessage(cc.msgs.mealCancelledText, nil)

	default:
		cc.answer(cc.msgs.cbUnknownAction, false)
	}
}

func (h *Handler) startPendingMealCallback(cc callbackContext, rawBefore string) {
	before, err := parseSatiety(rawBefore)
	if err != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	now := h.now().UTC()
	pendingID, err := h.store.CreatePendingMeal(cc.ctx, storage.PendingMeal{
		UserID:        cc.userID,
		ChatID:        cc.chatID,
		Locale:        string(cc.locale),
		StartedAt:     now,
		SatietyBefore: before,
		RemindAt:      now.Add(h.afterQuestionDelay),
	})
	if err != nil {
		log.Printf("create pending meal for user %d: %v", cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	delayMinutes := int(h.afterQuestionDelay / time.Minute)
	if delayMinutes < 1 {
		delayMinutes = 1
	}

	cc.answer("", false)
	cc.updateMessage(
		cc.msgs.mealWaitingText(before, delayMinutes),
		pendingWaitingKeyboard(cc.locale, pendingID),
	)
}

func (h *Handler) promptPendingAfterCallback(cc callbackContext, rawID string) {
	pendingID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || pendingID <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}

	pm, err := h.store.GetPendingMeal(cc.ctx, cc.userID, pendingID)
	if err != nil {
		log.Printf("get pending meal %d for user %d: %v", pendingID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if pm == nil {
		cc.answer(cc.msgs.cbMealExpired, false)
		return
	}
	if pm.Status == storage.PendingStatusCompleted {
		cc.answer(cc.msgs.cbAlreadySaved, false)
		return
	}
	now := h.now().UTC()
	if pm.Status != storage.PendingStatusPending || !pm.StartedAt.Add(pendingMealExpiration).After(now) {
		cc.answer(cc.msgs.cbMealExpired, false)
		return
	}

	cc.answer("", false)
	cc.updateMessage(cc.msgs.mealReminderText(pm.SatietyBefore), pendingAfterKeyboard(cc.locale, pendingID))
}

func (h *Handler) completePendingMealCallback(cc callbackContext, payload string) {
	parts := strings.Split(payload, ":")
	if len(parts) != 2 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	pendingID, errID := strconv.ParseInt(parts[0], 10, 64)
	if errID != nil || pendingID <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	after, errAfter := parseSatiety(parts[1])
	if errAfter != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	prevMeal, prevErr := h.store.LatestMeal(cc.ctx, cc.userID)
	if prevErr != nil {
		log.Printf("fetch latest meal for user %d: %v", cc.userID, prevErr)
	}

	now := h.now().UTC()
	mealID, startedAt, before, err := h.store.CompletePendingMeal(
		cc.ctx,
		cc.userID,
		pendingID,
		after,
		now,
		now.Add(-pendingMealExpiration),
	)
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrPendingMealAlreadyCompleted):
			cc.answer(cc.msgs.cbAlreadySaved, false)
		case errors.Is(err, storage.ErrPendingMealExpired), errors.Is(err, storage.ErrPendingMealNotFound):
			cc.answer(cc.msgs.cbMealExpired, false)
		default:
			log.Printf("complete pending meal %d for user %d: %v", pendingID, cc.userID, err)
			cc.answer(cc.msgs.cbSaveError, true)
		}
		return
	}

	h.finishMealSaved(cc, mealID, startedAt, before, after, prevMeal)
}

func (h *Handler) cancelPendingMealCallback(cc callbackContext, rawID string) {
	pendingID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || pendingID <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}

	if err := h.store.CancelPendingMeal(cc.ctx, cc.userID, pendingID); err != nil {
		switch {
		case errors.Is(err, storage.ErrPendingMealAlreadyCompleted):
			cc.answer(cc.msgs.cbAlreadySaved, false)
		case errors.Is(err, storage.ErrPendingMealExpired), errors.Is(err, storage.ErrPendingMealNotFound):
			cc.answer(cc.msgs.cbMealExpired, false)
		default:
			log.Printf("cancel pending meal %d for user %d: %v", pendingID, cc.userID, err)
			cc.answer(cc.msgs.cbSaveError, true)
		}
		return
	}

	cc.answer(cc.msgs.cbCancelled, false)
	cc.updateMessage(cc.msgs.mealCancelledText, nil)
}

func (h *Handler) backdateOffsetCallback(cc callbackContext, rawMinutes string) {
	mins, err := strconv.Atoi(rawMinutes)
	if err != nil || mins <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}

	recordedAt := h.now().UTC().Add(-time.Duration(mins) * time.Minute)
	localTime := recordedAt.In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(
		cc.msgs.backdateStepBeforeText(localTime),
		backdatedBeforeKeyboard(cc.locale, recordedAt.Unix()),
	)
}

func (h *Handler) handleBackdateTimeInput(ctx context.Context, s Sender, chatID, userID int64, locale Locale, text string) {
	msgs := messagesFor(locale)
	hour, minute, ok := parseClockHHMM(text)
	if !ok {
		h.sendText(ctx, s, chatID, msgs.backdateTimeInvalid)
		return
	}

	nowLocal := h.now().In(h.loc)
	chosen := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), hour, minute, 0, 0, h.loc)
	if chosen.After(nowLocal) {
		h.sendText(ctx, s, chatID, msgs.backdateTimeFuture)
		return
	}

	h.setAwaitingBackdateTime(userID, "")
	localTime := chosen.Format("02.01.2006 15:04")
	if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        msgs.backdateStepBeforeText(localTime),
		ReplyMarkup: backdatedBeforeKeyboard(locale, chosen.UTC().Unix()),
	}); err != nil {
		log.Printf("send backdated before prompt for user %d: %v", userID, err)
	}
}

func (h *Handler) backdatedBeforeCallback(cc callbackContext, payload string) {
	parts := strings.Split(payload, ":")
	if len(parts) != 2 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	ts, errTS := strconv.ParseInt(parts[0], 10, 64)
	before, errBefore := parseSatiety(parts[1])
	if errTS != nil || ts <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	if errBefore != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	localTime := time.Unix(ts, 0).In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(
		cc.msgs.backdateStepAfterText(localTime, before),
		backdatedAfterKeyboard(cc.locale, ts, before),
	)
}

func (h *Handler) backdatedBackCallback(cc callbackContext, rawTS string) {
	ts, err := strconv.ParseInt(rawTS, 10, 64)
	if err != nil || ts <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	localTime := time.Unix(ts, 0).In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(
		cc.msgs.backdateStepBeforeText(localTime),
		backdatedBeforeKeyboard(cc.locale, ts),
	)
}

func (h *Handler) saveBackdatedMealCallback(cc callbackContext, payload string) {
	parts := strings.Split(payload, ":")
	if len(parts) != 3 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	ts, errTS := strconv.ParseInt(parts[0], 10, 64)
	if errTS != nil || ts <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	before, errBefore := parseSatiety(parts[1])
	after, errAfter := parseSatiety(parts[2])
	if errBefore != nil || errAfter != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	if cc.hasMsg && !h.claimSaveKey(cc.chatID, cc.messageID) {
		cc.answer(cc.msgs.cbAlreadySaved, false)
		return
	}

	prevMeal, prevErr := h.store.LatestMeal(cc.ctx, cc.userID)
	if prevErr != nil {
		log.Printf("fetch latest meal for user %d: %v", cc.userID, prevErr)
	}

	recordedAt := time.Unix(ts, 0).UTC()
	mealID, err := h.store.SaveMeal(cc.ctx, storage.Meal{
		UserID:        cc.userID,
		RecordedAt:    recordedAt,
		FinishedAt:    nil,
		Backdated:     true,
		SatietyBefore: before,
		SatietyAfter:  after,
	})
	if err != nil {
		if cc.hasMsg {
			h.releaseSaveKey(cc.chatID, cc.messageID)
		}
		log.Printf("save backdated meal for user %d: %v", cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	h.finishMealSaved(cc, mealID, recordedAt, before, after, prevMeal)
}

func (h *Handler) saveMealCallback(cc callbackContext, payload string) {
	parts := strings.Split(payload, ":")
	if len(parts) != 2 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	before, errBefore := parseSatiety(parts[0])
	after, errAfter := parseSatiety(parts[1])
	if errBefore != nil || errAfter != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	if cc.hasMsg && !h.claimSaveKey(cc.chatID, cc.messageID) {
		cc.answer(cc.msgs.cbAlreadySaved, false)
		return
	}

	prevMeal, prevErr := h.store.LatestMeal(cc.ctx, cc.userID)
	if prevErr != nil {
		log.Printf("fetch latest meal for user %d: %v", cc.userID, prevErr)
	}

	now := h.now().UTC()
	mealID, err := h.store.SaveMeal(cc.ctx, storage.Meal{
		UserID:        cc.userID,
		RecordedAt:    now,
		SatietyBefore: before,
		SatietyAfter:  after,
	})
	if err != nil {
		if cc.hasMsg {
			h.releaseSaveKey(cc.chatID, cc.messageID)
		}
		log.Printf("save meal for user %d: %v", cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	h.finishMealSaved(cc, mealID, now, before, after, prevMeal)
}

func (h *Handler) finishMealSaved(
	cc callbackContext,
	mealID int64,
	recordedAt time.Time,
	before, after int,
	prevMeal *storage.Meal,
) {
	var markup models.ReplyMarkup
	if h.weighInInterval > 0 {
		count, countErr := h.store.CountMealsSinceLastWeight(cc.ctx, cc.userID)
		if countErr != nil {
			log.Printf("count meals since last weight for user %d: %v", cc.userID, countErr)
		} else if count >= h.weighInInterval {
			markup = weighInPromptKeyboard(cc.locale)
		}
	}

	cc.answer(cc.msgs.cbSaved, false)
	localTime := recordedAt.In(h.loc).Format("02.01.2006 15:04")
	delta := formatSignedDelta(after - before)
	confirmation := cc.msgs.mealSavedConfirmation(localTime, before, after, delta)
	if prevMeal != nil && prevMeal.NextSatietyTarget != nil {
		confirmation += "\n" + cc.msgs.nextTargetComparison(*prevMeal.NextSatietyTarget, before)
	}
	cc.updateMessage(confirmation, markup)

	totalMeals, countErr := h.store.CountMeals(cc.ctx, cc.userID)
	if countErr != nil {
		log.Printf("count meals for user %d: %v", cc.userID, countErr)
		return
	}
	if totalMeals > nextMealTargetMinRecords {
		if _, sendErr := cc.sender.SendMessage(cc.ctx, &tgbot.SendMessageParams{
			ChatID:      cc.chatID,
			Text:        cc.msgs.nextTargetPrompt,
			ReplyMarkup: nextTargetKeyboard(cc.locale, mealID),
		}); sendErr != nil {
			log.Printf("send next meal target prompt for user %d: %v", cc.userID, sendErr)
		}
	}
}

func (h *Handler) saveNextTargetCallback(cc callbackContext, payload string) {
	parts := strings.Split(payload, ":")
	if len(parts) != 2 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	mealID, errID := strconv.ParseInt(parts[0], 10, 64)
	if errID != nil || mealID <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	target, errTarget := parseSatiety(parts[1])
	if errTarget != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	if err := h.store.SetMealNextTarget(cc.ctx, cc.userID, mealID, target); err != nil {
		log.Printf("save next meal target for user %d meal %d: %v", cc.userID, mealID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	cc.answer(cc.msgs.cbSaved, false)
	cc.updateMessage(cc.msgs.nextTargetSaved(target), nil)
}

func parseSatiety(raw string) (int, error) {
	val, err := strconv.Atoi(raw)
	if err != nil || val < 1 || val > 10 {
		return 0, fmt.Errorf("satiety %q must be between 1 and 10", raw)
	}
	return val, nil
}

func parseClockHHMM(raw string) (hour, minute int, ok bool) {
	trimmed := strings.TrimSpace(raw)
	parts := strings.Split(trimmed, ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	if len(parts[0]) < 1 || len(parts[0]) > 2 || len(parts[1]) != 2 {
		return 0, 0, false
	}
	h, errH := strconv.Atoi(parts[0])
	m, errM := strconv.Atoi(parts[1])
	if errH != nil || errM != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, false
	}
	return h, m, true
}

func formatSignedDelta(delta int) string {
	if delta > 0 {
		return fmt.Sprintf("+%d", delta)
	}
	return strconv.Itoa(delta)
}
