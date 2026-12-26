package bot

import (
	"context"
	"log"
	"strconv"
	"strings"
	"time"

	tgbot "github.com/go-telegram/bot"

	"meal-bot/internal/storage"
)

func (h *Handler) handleSnackCallback(cc callbackContext, data string) {
	switch {
	case strings.HasPrefix(data, "snack:before:"):
		h.saveSnackCallback(cc, strings.TrimPrefix(data, "snack:before:"))

	case data == "snack:backdate:menu":
		h.setAwaitingBackdateTime(cc.userID, "")
		cc.answer("", false)
		cc.updateMessage(cc.msgs.snackBackdateChooseTime, snackBackdateMenuKeyboard(cc.locale))

	case strings.HasPrefix(data, "snack:backdate:offset:"):
		h.snackBackdateOffsetCallback(cc, strings.TrimPrefix(data, "snack:backdate:offset:"))

	case data == "snack:backdate:custom":
		h.setAwaitingBackdateTime(cc.userID, storage.RecordKindSnack)
		cc.answer("", false)
		cc.updateMessage(cc.msgs.snackBackdateCustomPrompt, nil)

	case strings.HasPrefix(data, "snack:bd:before:"):
		h.saveBackdatedSnackCallback(cc, strings.TrimPrefix(data, "snack:bd:before:"))

	case data == "snack:back":
		h.setAwaitingBackdateTime(cc.userID, "")
		cc.answer("", false)
		cc.updateMessage(cc.msgs.snackBeforeText, snackBeforeKeyboard(cc.locale))

	case data == "snack:cancel":
		h.setAwaitingBackdateTime(cc.userID, "")
		cc.answer(cc.msgs.cbCancelled, false)
		cc.updateMessage(cc.msgs.snackCancelledText, nil)

	default:
		cc.answer(cc.msgs.cbUnknownAction, false)
	}
}

func (h *Handler) saveSnackCallback(cc callbackContext, rawBefore string) {
	before, err := parseSatiety(rawBefore)
	if err != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	if cc.hasMsg && !h.claimSaveKey(cc.chatID, cc.messageID) {
		cc.answer(cc.msgs.cbAlreadySaved, false)
		return
	}

	now := h.now().UTC()
	if _, err := h.store.SaveSnack(cc.ctx, storage.Snack{
		UserID:        cc.userID,
		RecordedAt:    now,
		SatietyBefore: before,
		Backdated:     false,
	}); err != nil {
		if cc.hasMsg {
			h.releaseSaveKey(cc.chatID, cc.messageID)
		}
		log.Printf("save snack for user %d: %v", cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	h.finishSnackSaved(cc, now, before)
}

func (h *Handler) snackBackdateOffsetCallback(cc callbackContext, rawMinutes string) {
	mins, err := strconv.Atoi(rawMinutes)
	if err != nil || mins <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}

	recordedAt := h.now().UTC().Add(-time.Duration(mins) * time.Minute)
	localTime := recordedAt.In(h.loc).Format("02.01.2006 15:04")
	cc.answer("", false)
	cc.updateMessage(
		cc.msgs.snackBackdateBeforeText(localTime),
		snackBackdatedBeforeKeyboard(cc.locale, recordedAt.Unix()),
	)
}

func (h *Handler) handleSnackBackdateTimeInput(ctx context.Context, s Sender, chatID, userID int64, locale Locale, text string) {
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
		Text:        msgs.snackBackdateBeforeText(localTime),
		ReplyMarkup: snackBackdatedBeforeKeyboard(locale, chosen.UTC().Unix()),
	}); err != nil {
		log.Printf("send backdated snack before prompt for user %d: %v", userID, err)
	}
}

func (h *Handler) saveBackdatedSnackCallback(cc callbackContext, payload string) {
	parts := strings.Split(payload, ":")
	if len(parts) != 2 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	ts, errTS := strconv.ParseInt(parts[0], 10, 64)
	if errTS != nil || ts <= 0 {
		cc.answer(cc.msgs.cbInvalidData, true)
		return
	}
	before, errBefore := parseSatiety(parts[1])
	if errBefore != nil {
		cc.answer(cc.msgs.cbInvalidValue, true)
		return
	}

	if cc.hasMsg && !h.claimSaveKey(cc.chatID, cc.messageID) {
		cc.answer(cc.msgs.cbAlreadySaved, false)
		return
	}

	recordedAt := time.Unix(ts, 0).UTC()
	if _, err := h.store.SaveSnack(cc.ctx, storage.Snack{
		UserID:        cc.userID,
		RecordedAt:    recordedAt,
		SatietyBefore: before,
		Backdated:     true,
	}); err != nil {
		if cc.hasMsg {
			h.releaseSaveKey(cc.chatID, cc.messageID)
		}
		log.Printf("save backdated snack for user %d: %v", cc.userID, err)
		cc.answer(cc.msgs.cbSaveError, true)
		return
	}

	h.finishSnackSaved(cc, recordedAt, before)
}

func (h *Handler) finishSnackSaved(cc callbackContext, recordedAt time.Time, before int) {
	cc.answer(cc.msgs.cbSaved, false)
	localTime := recordedAt.In(h.loc).Format("02.01.2006 15:04")
	cc.updateMessage(cc.msgs.snackSavedConfirmation(localTime, before), nil)
}
