package bot

import (
	"context"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"meal-bot/internal/storage"
)

const historyPageSize = 5

func (h *Handler) handleHistoryCommand(ctx context.Context, s Sender, chatID, userID int64, locale Locale) {
	text, markup, ok := h.buildHistoryPage(ctx, userID, locale, 0)
	if !ok {
		h.sendTextWithMainMenu(ctx, s, chatID, locale, text)
		return
	}
	if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ReplyMarkup: markup,
	}); err != nil {
		log.Printf("send meal history for user %d: %v", userID, err)
	}
}

func (h *Handler) handleHistoryCallback(cc callbackContext, data string) {
	switch {
	case data == "history:close":
		h.clearAwaitingEditTime(cc.userID)
		cc.answer(cc.msgs.cbCancelled, false)
		cc.updateMessage(cc.msgs.historyClosed, nil)

	case strings.HasPrefix(data, "history:list:"):
		h.clearAwaitingEditTime(cc.userID)
		page, err := strconv.Atoi(strings.TrimPrefix(data, "history:list:"))
		if err != nil || page < 0 {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		text, markup, _ := h.buildHistoryPage(cc.ctx, cc.userID, cc.locale, page)
		cc.answer("", false)
		cc.updateMessage(text, markup)

	case strings.HasPrefix(data, "history:snack:"):
		h.handleSnackHistoryCallback(cc, strings.TrimPrefix(data, "history:snack:"))

	case strings.HasPrefix(data, "history:view:"):
		h.clearAwaitingEditTime(cc.userID)
		mealID, page, ok := parseMealAndPage(strings.TrimPrefix(data, "history:view:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.showMealDetailCallback(cc, mealID, page, "")

	case strings.HasPrefix(data, "history:edit:before:"):
		h.clearAwaitingEditTime(cc.userID)
		mealID, page, ok := parseMealAndPage(strings.TrimPrefix(data, "history:edit:before:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.promptEditSatietyCallback(cc, "before", mealID, page)

	case strings.HasPrefix(data, "history:edit:after:"):
		h.clearAwaitingEditTime(cc.userID)
		mealID, page, ok := parseMealAndPage(strings.TrimPrefix(data, "history:edit:after:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.promptEditSatietyCallback(cc, "after", mealID, page)

	case strings.HasPrefix(data, "history:set:before:"):
		h.clearAwaitingEditTime(cc.userID)
		h.applyEditSatietyCallback(cc, "before", strings.TrimPrefix(data, "history:set:before:"))

	case strings.HasPrefix(data, "history:set:after:"):
		h.clearAwaitingEditTime(cc.userID)
		h.applyEditSatietyCallback(cc, "after", strings.TrimPrefix(data, "history:set:after:"))

	case strings.HasPrefix(data, "history:edit:time:"):
		mealID, page, ok := parseMealAndPage(strings.TrimPrefix(data, "history:edit:time:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.promptEditTimeCallback(cc, mealID, page)

	case strings.HasPrefix(data, "history:del:"):
		h.clearAwaitingEditTime(cc.userID)
		mealID, page, ok := parseMealAndPage(strings.TrimPrefix(data, "history:del:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.promptDeleteMealCallback(cc, mealID, page)

	case strings.HasPrefix(data, "history:delconfirm:"):
		h.clearAwaitingEditTime(cc.userID)
		mealID, page, ok := parseMealAndPage(strings.TrimPrefix(data, "history:delconfirm:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.confirmDeleteMealCallback(cc, mealID, page)

	default:
		cc.answer(cc.msgs.cbUnknownAction, false)
	}
}

func (h *Handler) handleSnackHistoryCallback(cc callbackContext, sub string) {
	switch {
	case strings.HasPrefix(sub, "view:"):
		h.clearAwaitingEditTime(cc.userID)
		snackID, page, ok := parseMealAndPage(strings.TrimPrefix(sub, "view:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.showSnackDetailCallback(cc, snackID, page, "")

	case strings.HasPrefix(sub, "edit:before:"):
		h.clearAwaitingEditTime(cc.userID)
		snackID, page, ok := parseMealAndPage(strings.TrimPrefix(sub, "edit:before:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.promptEditSnackBeforeCallback(cc, snackID, page)

	case strings.HasPrefix(sub, "set:before:"):
		h.clearAwaitingEditTime(cc.userID)
		h.applyEditSnackBeforeCallback(cc, strings.TrimPrefix(sub, "set:before:"))

	case strings.HasPrefix(sub, "edit:time:"):
		snackID, page, ok := parseMealAndPage(strings.TrimPrefix(sub, "edit:time:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.promptEditSnackTimeCallback(cc, snackID, page)

	case strings.HasPrefix(sub, "del:"):
		h.clearAwaitingEditTime(cc.userID)
		snackID, page, ok := parseMealAndPage(strings.TrimPrefix(sub, "del:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.promptDeleteSnackCallback(cc, snackID, page)

	case strings.HasPrefix(sub, "delconfirm:"):
		h.clearAwaitingEditTime(cc.userID)
		snackID, page, ok := parseMealAndPage(strings.TrimPrefix(sub, "delconfirm:"))
		if !ok {
			cc.answer(cc.msgs.cbInvalidData, true)
			return
		}
		h.confirmDeleteSnackCallback(cc, snackID, page)

	default:
		cc.answer(cc.msgs.cbUnknownAction, false)
	}
}

// buildHistoryPage queries a page of meals and snacks for userID, clamping page to valid bounds.
// It returns (text, markup, hasEntries).
func (h *Handler) buildHistoryPage(ctx context.Context, userID int64, locale Locale, page int) (string, models.ReplyMarkup, bool) {
	msgs := messagesFor(locale)
	if page < 0 {
		page = 0
	}

	entries, total, err := h.store.ListRecentHistory(ctx, userID, historyPageSize, page*historyPageSize)
	if err != nil {
		log.Printf("list recent history for user %d: %v", userID, err)
		return msgs.historyDBError, nil, false
	}
	if total == 0 {
		return msgs.historyEmpty, nil, false
	}

	totalPages := (total + historyPageSize - 1) / historyPageSize
	if page >= totalPages {
		page = totalPages - 1
		entries, total, err = h.store.ListRecentHistory(ctx, userID, historyPageSize, page*historyPageSize)
		if err != nil {
			log.Printf("list recent history (clamped) for user %d: %v", userID, err)
			return msgs.historyDBError, nil, false
		}
		if total == 0 {
			return msgs.historyEmpty, nil, false
		}
		totalPages = (total + historyPageSize - 1) / historyPageSize
	}

	return msgs.historyHeader(page+1, totalPages, total),
		historyListKeyboard(locale, h.loc, entries, page, totalPages),
		true
}

func (h *Handler) showMealDetailCallback(cc callbackContext, mealID int64, page int, cbText string) {
	meal, err := h.store.GetMeal(cc.ctx, cc.userID, mealID)
	if err != nil {
		log.Printf("get meal %d for user %d: %v", mealID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if meal == nil {
		cc.answer(cc.msgs.cbMealNotFound, false)
		return
	}

	cc.answer(cbText, false)
	cc.updateMessage(h.formatMealDetail(cc.locale, meal), mealDetailKeyboard(cc.locale, meal.ID, page))
}

func (h *Handler) formatMealDetail(locale Locale, meal *storage.Meal) string {
	msgs := messagesFor(locale)
	localTime := meal.RecordedAt.In(h.loc).Format("02.01.2006 15:04")
	delta := formatSignedDelta(meal.SatietyAfter - meal.SatietyBefore)
	return msgs.mealDetailText(localTime, meal.SatietyBefore, meal.SatietyAfter, delta, meal.NextSatietyTarget, meal.Backdated)
}

func (h *Handler) showSnackDetailCallback(cc callbackContext, snackID int64, page int, cbText string) {
	snack, err := h.store.GetSnack(cc.ctx, cc.userID, snackID)
	if err != nil {
		log.Printf("get snack %d for user %d: %v", snackID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if snack == nil {
		cc.answer(cc.msgs.cbSnackNotFound, false)
		return
	}

	cc.answer(cbText, false)
	cc.updateMessage(h.formatSnackDetail(cc.locale, snack), snackDetailKeyboard(cc.locale, snack.ID, page))
}

func (h *Handler) formatSnackDetail(locale Locale, snack *storage.Snack) string {
	msgs := messagesFor(locale)
	localTime := snack.RecordedAt.In(h.loc).Format("02.01.2006 15:04")
	return msgs.snackDetailText(localTime, snack.SatietyBefore, snack.Backdated)
}

func parseMealAndPage(payload string) (mealID int64, page int, ok bool) {
	parts := strings.Split(payload, ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	id, errID := strconv.ParseInt(parts[0], 10, 64)
	p, errPage := strconv.Atoi(parts[1])
	if errID != nil || id <= 0 || errPage != nil || p < 0 {
		return 0, 0, false
	}
	return id, p, true
}

func (h *Handler) promptEditSatietyCallback(cc callbackContext, field string, mealID int64, page int) {
	meal, err := h.store.GetMeal(cc.ctx, cc.userID, mealID)
	if err != nil {
		log.Printf("get meal %d for edit %s user %d: %v", mealID, field, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if meal == nil {
		cc.answer(cc.msgs.cbMealNotFound, false)
		return
	}

	localTime := meal.RecordedAt.In(h.loc).Format("02.01.2006 15:04")
	var prompt string
	if field == "before" {
		prompt = cc.msgs.editBeforePrompt(localTime, meal.SatietyBefore)
	} else {
		prompt = cc.msgs.editAfterPrompt(localTime, meal.SatietyAfter)
	}

	cc.answer("", false)
	cc.updateMessage(prompt, mealEditSatietyKeyboard(cc.locale, field, meal.ID, page))
}

func (h *Handler) applyEditSatietyCallback(cc callbackContext, field, payload string) {
	parts := strings.Split(payload, ":")
	if len(parts) != 3 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	mealID, errID := strconv.ParseInt(parts[0], 10, 64)
	page, errPage := strconv.Atoi(parts[1])
	val, errVal := parseSatiety(parts[2])
	if errID != nil || mealID <= 0 || errPage != nil || page < 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	if errVal != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	meal, err := h.store.GetMeal(cc.ctx, cc.userID, mealID)
	if err != nil {
		log.Printf("get meal %d for set %s user %d: %v", mealID, field, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if meal == nil {
		cc.answer(cc.msgs.cbMealNotFound, false)
		return
	}

	if field == "before" {
		meal.SatietyBefore = val
	} else {
		meal.SatietyAfter = val
	}

	if err := h.store.UpdateMeal(cc.ctx, *meal); err != nil {
		if errors.Is(err, storage.ErrMealNotFound) {
			cc.answer(cc.msgs.cbMealNotFound, false)
			return
		}
		log.Printf("update meal %d for user %d: %v", mealID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	cc.answer(cc.msgs.cbSaved, false)
	cc.updateMessage(h.formatMealDetail(cc.locale, meal), mealDetailKeyboard(cc.locale, meal.ID, page))
}

func (h *Handler) promptEditSnackBeforeCallback(cc callbackContext, snackID int64, page int) {
	snack, err := h.store.GetSnack(cc.ctx, cc.userID, snackID)
	if err != nil {
		log.Printf("get snack %d for edit before user %d: %v", snackID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if snack == nil {
		cc.answer(cc.msgs.cbSnackNotFound, false)
		return
	}

	localTime := snack.RecordedAt.In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(cc.msgs.snackEditBeforePrompt(localTime, snack.SatietyBefore), snackEditBeforeKeyboard(cc.locale, snack.ID, page))
}

func (h *Handler) applyEditSnackBeforeCallback(cc callbackContext, payload string) {
	parts := strings.Split(payload, ":")
	if len(parts) != 3 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	snackID, errID := strconv.ParseInt(parts[0], 10, 64)
	page, errPage := strconv.Atoi(parts[1])
	val, errVal := parseSatiety(parts[2])
	if errID != nil || snackID <= 0 || errPage != nil || page < 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	if errVal != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	snack, err := h.store.GetSnack(cc.ctx, cc.userID, snackID)
	if err != nil {
		log.Printf("get snack %d for set before user %d: %v", snackID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if snack == nil {
		cc.answer(cc.msgs.cbSnackNotFound, false)
		return
	}

	snack.SatietyBefore = val
	if err := h.store.UpdateSnack(cc.ctx, *snack); err != nil {
		if errors.Is(err, storage.ErrSnackNotFound) {
			cc.answer(cc.msgs.cbSnackNotFound, false)
			return
		}
		log.Printf("update snack %d for user %d: %v", snackID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	cc.answer(cc.msgs.cbSaved, false)
	cc.updateMessage(h.formatSnackDetail(cc.locale, snack), snackDetailKeyboard(cc.locale, snack.ID, page))
}

func (h *Handler) promptEditTimeCallback(cc callbackContext, mealID int64, page int) {
	meal, err := h.store.GetMeal(cc.ctx, cc.userID, mealID)
	if err != nil {
		log.Printf("get meal %d for edit time user %d: %v", mealID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if meal == nil {
		cc.answer(cc.msgs.cbMealNotFound, false)
		return
	}

	h.setAwaitingEditTime(cc.userID, storage.RecordKindMeal, meal.ID, page)
	localTime := meal.RecordedAt.In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(cc.msgs.editTimePrompt(localTime), nil)
}

func (h *Handler) promptEditSnackTimeCallback(cc callbackContext, snackID int64, page int) {
	snack, err := h.store.GetSnack(cc.ctx, cc.userID, snackID)
	if err != nil {
		log.Printf("get snack %d for edit time user %d: %v", snackID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if snack == nil {
		cc.answer(cc.msgs.cbSnackNotFound, false)
		return
	}

	h.setAwaitingEditTime(cc.userID, storage.RecordKindSnack, snack.ID, page)
	localTime := snack.RecordedAt.In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(cc.msgs.snackEditTimePrompt(localTime), nil)
}

func (h *Handler) handleEditTimeInput(ctx context.Context, s Sender, chatID, userID int64, locale Locale, text string, st editTimeState) {
	if st.kind == storage.RecordKindSnack {
		h.handleEditSnackTimeInput(ctx, s, chatID, userID, locale, text, st)
		return
	}

	msgs := messagesFor(locale)
	meal, err := h.store.GetMeal(ctx, userID, st.recordID)
	if err != nil {
		log.Printf("get meal %d for edit time input user %d: %v", st.recordID, userID, err)
		h.clearAwaitingEditTime(userID)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.historyDBError)
		return
	}
	if meal == nil {
		h.clearAwaitingEditTime(userID)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.cbMealNotFound)
		return
	}

	chosen, ok := parseEditTimestamp(text, meal.RecordedAt.In(h.loc), h.loc)
	if !ok {
		h.sendText(ctx, s, chatID, msgs.editTimeInvalid)
		return
	}
	if chosen.After(h.now().In(h.loc)) {
		h.sendText(ctx, s, chatID, msgs.editTimeFuture)
		return
	}

	meal.RecordedAt = chosen.UTC()
	if err := h.store.UpdateMeal(ctx, *meal); err != nil {
		h.clearAwaitingEditTime(userID)
		if errors.Is(err, storage.ErrMealNotFound) {
			h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.cbMealNotFound)
			return
		}
		log.Printf("update meal %d time for user %d: %v", meal.ID, userID, err)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.historyDBError)
		return
	}

	h.clearAwaitingEditTime(userID)
	if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        msgs.editTimeSaved + "\n\n" + h.formatMealDetail(locale, meal),
		ReplyMarkup: mealDetailKeyboard(locale, meal.ID, st.page),
	}); err != nil {
		log.Printf("send updated meal detail for user %d: %v", userID, err)
	}
}

func (h *Handler) handleEditSnackTimeInput(ctx context.Context, s Sender, chatID, userID int64, locale Locale, text string, st editTimeState) {
	msgs := messagesFor(locale)
	snack, err := h.store.GetSnack(ctx, userID, st.recordID)
	if err != nil {
		log.Printf("get snack %d for edit time input user %d: %v", st.recordID, userID, err)
		h.clearAwaitingEditTime(userID)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.historyDBError)
		return
	}
	if snack == nil {
		h.clearAwaitingEditTime(userID)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.cbSnackNotFound)
		return
	}

	chosen, ok := parseEditTimestamp(text, snack.RecordedAt.In(h.loc), h.loc)
	if !ok {
		h.sendText(ctx, s, chatID, msgs.editTimeInvalid)
		return
	}
	if chosen.After(h.now().In(h.loc)) {
		h.sendText(ctx, s, chatID, msgs.editTimeFuture)
		return
	}

	snack.RecordedAt = chosen.UTC()
	if err := h.store.UpdateSnack(ctx, *snack); err != nil {
		h.clearAwaitingEditTime(userID)
		if errors.Is(err, storage.ErrSnackNotFound) {
			h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.cbSnackNotFound)
			return
		}
		log.Printf("update snack %d time for user %d: %v", snack.ID, userID, err)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.historyDBError)
		return
	}

	h.clearAwaitingEditTime(userID)
	if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        msgs.snackEditTimeSaved + "\n\n" + h.formatSnackDetail(locale, snack),
		ReplyMarkup: snackDetailKeyboard(locale, snack.ID, st.page),
	}); err != nil {
		log.Printf("send updated snack detail for user %d: %v", userID, err)
	}
}

func parseEditTimestamp(raw string, existingLocal time.Time, loc *time.Location) (time.Time, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, false
	}
	if hour, minute, ok := parseClockHHMM(trimmed); ok {
		return time.Date(existingLocal.Year(), existingLocal.Month(), existingLocal.Day(), hour, minute, 0, 0, loc), true
	}

	fields := strings.Fields(trimmed)
	if len(fields) != 2 {
		return time.Time{}, false
	}
	normalized := fields[0] + " " + fields[1]
	for _, layout := range []string{"02.01.2006 15:04", "2006-01-02 15:04"} {
		if parsed, err := time.ParseInLocation(layout, normalized, loc); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func (h *Handler) promptDeleteMealCallback(cc callbackContext, mealID int64, page int) {
	meal, err := h.store.GetMeal(cc.ctx, cc.userID, mealID)
	if err != nil {
		log.Printf("get meal %d for delete prompt user %d: %v", mealID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if meal == nil {
		cc.answer(cc.msgs.cbMealNotFound, false)
		return
	}

	localTime := meal.RecordedAt.In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(
		cc.msgs.deleteConfirmText(localTime, meal.SatietyBefore, meal.SatietyAfter),
		mealDeleteConfirmKeyboard(cc.locale, meal.ID, page),
	)
}

func (h *Handler) confirmDeleteMealCallback(cc callbackContext, mealID int64, page int) {
	if err := h.store.DeleteMeal(cc.ctx, cc.userID, mealID); err != nil {
		if errors.Is(err, storage.ErrMealNotFound) {
			cc.answer(cc.msgs.cbMealNotFound, false)
			return
		}
		log.Printf("delete meal %d for user %d: %v", mealID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	text, markup, _ := h.buildHistoryPage(cc.ctx, cc.userID, cc.locale, page)
	cc.answer(cc.msgs.cbDeleted, false)
	cc.updateMessage(text, markup)
}

func (h *Handler) promptDeleteSnackCallback(cc callbackContext, snackID int64, page int) {
	snack, err := h.store.GetSnack(cc.ctx, cc.userID, snackID)
	if err != nil {
		log.Printf("get snack %d for delete prompt user %d: %v", snackID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}
	if snack == nil {
		cc.answer(cc.msgs.cbSnackNotFound, false)
		return
	}

	localTime := snack.RecordedAt.In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(
		cc.msgs.snackDeleteConfirmText(localTime, snack.SatietyBefore),
		snackDeleteConfirmKeyboard(cc.locale, snack.ID, page),
	)
}

func (h *Handler) confirmDeleteSnackCallback(cc callbackContext, snackID int64, page int) {
	if err := h.store.DeleteSnack(cc.ctx, cc.userID, snackID); err != nil {
		if errors.Is(err, storage.ErrSnackNotFound) {
			cc.answer(cc.msgs.cbSnackNotFound, false)
			return
		}
		log.Printf("delete snack %d for user %d: %v", snackID, cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	text, markup, _ := h.buildHistoryPage(cc.ctx, cc.userID, cc.locale, page)
	cc.answer(cc.msgs.cbDeleted, false)
	cc.updateMessage(text, markup)
}
