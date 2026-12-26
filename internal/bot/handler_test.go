package bot

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"meal-bot/internal/config"
	"meal-bot/internal/storage"
)

type sentDoc struct {
	filename string
	caption  string
	content  string
}

type mockSender struct {
	sentMessages     []tgbot.SendMessageParams
	sentRichMessages []tgbot.SendRichMessageParams
	editedMsgs       []tgbot.EditMessageTextParams
	callbacks        []tgbot.AnswerCallbackQueryParams
	documents        []sentDoc
	deletedMsgs      []tgbot.DeleteMessageParams
	deleteErr        error
	nextMsgID        int
}

func (m *mockSender) SendMessage(_ context.Context, params *tgbot.SendMessageParams) (*models.Message, error) {
	m.nextMsgID++
	m.sentMessages = append(m.sentMessages, *params)
	return &models.Message{
		ID:   m.nextMsgID,
		Chat: models.Chat{ID: params.ChatID.(int64)},
		Text: params.Text,
	}, nil
}

func (m *mockSender) SendRichMessage(_ context.Context, params *tgbot.SendRichMessageParams) (*models.Message, error) {
	m.nextMsgID++
	m.sentRichMessages = append(m.sentRichMessages, *params)
	return &models.Message{
		ID:   m.nextMsgID,
		Chat: models.Chat{ID: params.ChatID.(int64)},
		Text: params.RichMessage.Markdown,
	}, nil
}

func (m *mockSender) EditMessageText(_ context.Context, params *tgbot.EditMessageTextParams) (*models.Message, error) {
	m.editedMsgs = append(m.editedMsgs, *params)
	return &models.Message{
		ID:   params.MessageID,
		Chat: models.Chat{ID: params.ChatID.(int64)},
		Text: params.Text,
	}, nil
}

func (m *mockSender) AnswerCallbackQuery(_ context.Context, params *tgbot.AnswerCallbackQueryParams) (bool, error) {
	m.callbacks = append(m.callbacks, *params)
	return true, nil
}

func (m *mockSender) SendDocument(_ context.Context, params *tgbot.SendDocumentParams) (*models.Message, error) {
	m.nextMsgID++
	upload := params.Document.(*models.InputFileUpload)
	raw, err := io.ReadAll(upload.Data)
	if err != nil {
		return nil, err
	}
	m.documents = append(m.documents, sentDoc{
		filename: upload.Filename,
		caption:  params.Caption,
		content:  string(raw),
	})
	return &models.Message{ID: m.nextMsgID}, nil
}

func (m *mockSender) DeleteMessage(_ context.Context, params *tgbot.DeleteMessageParams) (bool, error) {
	m.deletedMsgs = append(m.deletedMsgs, *params)
	if m.deleteErr != nil {
		return false, m.deleteErr
	}
	return true, nil
}

func newTestHandler(t *testing.T, now time.Time) (*Handler, *storage.SQLiteStore, *mockSender) {
	t.Helper()
	return newTestHandlerWithInterval(t, now, config.DefaultWeighInInterval)
}

func newTestHandlerWithInterval(t *testing.T, now time.Time, interval int) (*Handler, *storage.SQLiteStore, *mockSender) {
	t.Helper()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "bot_test.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	loc := time.FixedZone("UTC+2", 2*3600)
	h := NewHandler(store, loc, interval)
	h.now = func() time.Time { return now }
	return h, store, &mockSender{nextMsgID: 10}
}

func msgUpdate(userID, chatID int64, text string) *models.Update {
	return msgUpdateLang(userID, chatID, "", text)
}

func msgUpdateLang(userID, chatID int64, lang, text string) *models.Update {
	return &models.Update{
		Message: &models.Message{
			ID:   1,
			From: &models.User{ID: userID, LanguageCode: lang},
			Chat: models.Chat{ID: chatID},
			Text: text,
		},
	}
}

func cbUpdate(cbID string, userID, chatID int64, messageID int, data string) *models.Update {
	return cbUpdateLang(cbID, userID, chatID, "", messageID, data)
}

func cbUpdateLang(cbID string, userID, chatID int64, lang string, messageID int, data string) *models.Update {
	return &models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:   cbID,
			From: models.User{ID: userID, LanguageCode: lang},
			Data: data,
			Message: models.MaybeInaccessibleMessage{
				Type: models.MaybeInaccessibleMessageTypeMessage,
				Message: &models.Message{
					ID:   messageID,
					Chat: models.Chat{ID: chatID},
				},
			},
		},
	}
}

func TestStartShowsMainKeyboard(t *testing.T) {
	h, _, sender := newTestHandler(t, time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC))
	ctx := context.Background()

	h.HandleUpdate(ctx, sender, msgUpdate(101, 101, "/start"))

	if len(sender.sentMessages) != 1 {
		t.Fatalf("sentMessages = %d, want 1", len(sender.sentMessages))
	}
	if sender.sentMessages[0].Text != enMessages.welcomeText {
		t.Fatalf("welcome text = %q, want %q", sender.sentMessages[0].Text, enMessages.welcomeText)
	}
	kb, ok := sender.sentMessages[0].ReplyMarkup.(*models.ReplyKeyboardMarkup)
	if !ok {
		t.Fatalf("ReplyMarkup type = %T, want *models.ReplyKeyboardMarkup", sender.sentMessages[0].ReplyMarkup)
	}
	if len(kb.Keyboard) != 2 || len(kb.Keyboard[0]) != 2 || len(kb.Keyboard[1]) != 2 {
		t.Fatalf("unexpected keyboard shape: %+v", kb.Keyboard)
	}
	if kb.Keyboard[0][0].Text != enMessages.btnRecordMeal ||
		kb.Keyboard[0][1].Text != enMessages.btnRecordSnack ||
		kb.Keyboard[1][0].Text != enMessages.btnHistory ||
		kb.Keyboard[1][1].Text != enMessages.btnExportCSV {
		t.Fatalf("unexpected keyboard labels: %+v", kb.Keyboard)
	}
}

func TestRecordMealFlowBackCancelAndDedup(t *testing.T) {
	fixedNow := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, fixedNow)
	ctx := context.Background()

	// Step 1: tap record button
	h.HandleUpdate(ctx, sender, msgUpdate(77, 77, enMessages.btnRecordMeal))
	if len(sender.sentMessages) != 1 {
		t.Fatalf("expected step 1 prompt, got %d messages", len(sender.sentMessages))
	}

	// Select before=3 -> shows step 2
	h.HandleUpdate(ctx, sender, cbUpdate("cb1", 77, 77, 11, "meal:before:3"))
	if len(sender.editedMsgs) != 1 || !strings.Contains(sender.editedMsgs[0].Text, "Satiety before: 3/10") {
		t.Fatalf("unexpected step 2 edit: %+v", sender.editedMsgs)
	}

	// Go back -> returns to step 1
	h.HandleUpdate(ctx, sender, cbUpdate("cb2", 77, 77, 11, "meal:back"))
	if len(sender.editedMsgs) != 2 || !strings.Contains(sender.editedMsgs[1].Text, "Step 1/2") {
		t.Fatalf("unexpected back edit: %+v", sender.editedMsgs)
	}

	// Select before=3 then after=8
	h.HandleUpdate(ctx, sender, cbUpdate("cb3", 77, 77, 11, "meal:before:3"))
	h.HandleUpdate(ctx, sender, cbUpdate("cb4", 77, 77, 11, "meal:after:3:8"))

	// Duplicate tap on same message ID must not create a second row.
	h.HandleUpdate(ctx, sender, cbUpdate("cb5", 77, 77, 11, "meal:after:3:8"))

	meals, err := store.ListMeals(ctx, 77, nil, nil)
	if err != nil {
		t.Fatalf("ListMeals: %v", err)
	}
	if len(meals) != 1 {
		t.Fatalf("len(meals) = %d, want 1", len(meals))
	}
	if meals[0].SatietyBefore != 3 || meals[0].SatietyAfter != 8 {
		t.Fatalf("saved meal = %+v, want before=3 after=8", meals[0])
	}

	lastEdit := sender.editedMsgs[len(sender.editedMsgs)-1]
	if !strings.Contains(lastEdit.Text, "24.11.2026 12:30") || !strings.Contains(lastEdit.Text, "+5") || !strings.Contains(lastEdit.Text, "Meal recorded") {
		t.Fatalf("unexpected confirmation text: %q", lastEdit.Text)
	}

	// Start another meal and cancel it -> still 1 meal in DB.
	h.HandleUpdate(ctx, sender, cbUpdate("cb6", 77, 77, 12, "meal:cancel"))
	meals, err = store.ListMeals(ctx, 77, nil, nil)
	if err != nil {
		t.Fatalf("ListMeals after cancel: %v", err)
	}
	if len(meals) != 1 {
		t.Fatalf("len(meals) after cancel = %d, want 1", len(meals))
	}
}

func TestExportPresetsAndCustomRange(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC) // 14:00 UTC+2
	h, store, sender := newTestHandler(t, now)
	ctx := context.Background()

	// Seed 2 meals: one 10 days ago, one today.
	oldTime := time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)
	todayTime := time.Date(2026, 11, 24, 8, 0, 0, 0, time.UTC)
	if _, err := store.SaveMeal(ctx, storage.Meal{UserID: 55, RecordedAt: oldTime, SatietyBefore: 2, SatietyAfter: 7}); err != nil {
		t.Fatalf("SaveMeal old: %v", err)
	}
	if _, err := store.SaveMeal(ctx, storage.Meal{UserID: 55, RecordedAt: todayTime, SatietyBefore: 4, SatietyAfter: 8}); err != nil {
		t.Fatalf("SaveMeal today: %v", err)
	}

	// Open export picker via button.
	h.HandleUpdate(ctx, sender, msgUpdate(55, 55, enMessages.btnExportCSV))
	if len(sender.sentMessages) != 1 {
		t.Fatalf("expected export picker message")
	}

	// Preset 7 days -> should include only todayTime (1 row + header = 2 CSV lines).
	h.HandleUpdate(ctx, sender, cbUpdate("e1", 55, 55, 11, "export:7d"))
	if len(sender.documents) != 1 {
		t.Fatalf("documents = %d, want 1", len(sender.documents))
	}
	if sender.documents[0].filename != "meals_last_7d.csv" {
		t.Fatalf("filename = %q, want meals_last_7d.csv", sender.documents[0].filename)
	}
	rows7d, err := csv.NewReader(strings.NewReader(sender.documents[0].content)).ReadAll()
	if err != nil || len(rows7d) != 2 {
		t.Fatalf("rows7d = %v (err=%v), want 2 rows", rows7d, err)
	}

	// Preset all -> 2 data rows + header = 3 lines.
	h.HandleUpdate(ctx, sender, cbUpdate("e2", 55, 55, 11, "export:all"))
	if len(sender.documents) != 2 || sender.documents[1].filename != "meals_all.csv" {
		t.Fatalf("unexpected documents after export:all: %+v", sender.documents)
	}
	rowsAll, err := csv.NewReader(strings.NewReader(sender.documents[1].content)).ReadAll()
	if err != nil || len(rowsAll) != 3 {
		t.Fatalf("rowsAll = %v (err=%v), want 3 rows", rowsAll, err)
	}

	// Custom range flow: click custom -> invalid text keeps awaiting -> valid empty range sends no file -> valid range sends file and clears state.
	h.HandleUpdate(ctx, sender, cbUpdate("e3", 55, 55, 11, "export:custom"))
	h.HandleUpdate(ctx, sender, msgUpdate(55, 55, "bad input"))
	if !h.isAwaitingRange(55) {
		t.Fatal("expected user 55 to remain in awaitingRange after invalid input")
	}
	errMsg := sender.sentMessages[len(sender.sentMessages)-1]
	if !strings.Contains(errMsg.Text, "Could not parse period") {
		t.Fatalf("expected English date-range error, got %q", errMsg.Text)
	}

	// Valid range with no meals -> clears awaitingRange, sends info message, no document.
	prevDocs := len(sender.documents)
	h.HandleUpdate(ctx, sender, msgUpdate(55, 55, "01.10.2026 - 05.10.2026"))
	if h.isAwaitingRange(55) {
		t.Fatal("expected awaitingRange to clear after valid range")
	}
	if len(sender.documents) != prevDocs {
		t.Fatalf("expected no document for empty date range, got %d docs", len(sender.documents)-prevDocs)
	}
	lastMsg := sender.sentMessages[len(sender.sentMessages)-1]
	if !strings.Contains(lastMsg.Text, "No records found") {
		t.Fatalf("expected empty-range message, got %q", lastMsg.Text)
	}

	// Custom range matching oldTime only.
	h.HandleUpdate(ctx, sender, cbUpdate("e4", 55, 55, 11, "export:custom"))
	h.HandleUpdate(ctx, sender, msgUpdate(55, 55, "14.11.2026"))
	if len(sender.documents) != prevDocs+1 {
		t.Fatalf("expected new document for 14.11.2026")
	}
	doc := sender.documents[len(sender.documents)-1]
	if doc.filename != "meals_2026-11-14.csv" {
		t.Fatalf("filename = %q, want meals_2026-11-14.csv", doc.filename)
	}

	// /cancel clears awaitingRange.
	h.HandleUpdate(ctx, sender, cbUpdate("e5", 55, 55, 11, "export:custom"))
	h.HandleUpdate(ctx, sender, msgUpdate(55, 55, "/cancel"))
	if h.isAwaitingRange(55) {
		t.Fatal("expected /cancel to clear awaitingRange")
	}
}

func TestResolveLocale(t *testing.T) {
	cases := []struct {
		in   string
		want Locale
	}{
		{"", LocaleEN},
		{"   ", LocaleEN},
		{"en", LocaleEN},
		{"EN", LocaleEN},
		{"en-US", LocaleEN},
		{"en_GB", LocaleEN},
		{"ru", LocaleRU},
		{"RU", LocaleRU},
		{"ru-RU", LocaleRU},
		{"ru_RU", LocaleRU},
		{"de", LocaleEN},
		{"es-ES", LocaleEN},
		{"uk", LocaleEN},
	}
	for _, tc := range cases {
		if got := resolveLocale(tc.in); got != tc.want {
			t.Errorf("resolveLocale(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLocalizationRussianFlow(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC)
	h, _, sender := newTestHandler(t, now)
	ctx := context.Background()

	// /start with ru-RU
	h.HandleUpdate(ctx, sender, msgUpdateLang(88, 88, "ru-RU", "/start"))
	if sender.sentMessages[0].Text != ruMessages.welcomeText {
		t.Fatalf("ru welcome = %q, want %q", sender.sentMessages[0].Text, ruMessages.welcomeText)
	}
	kb := sender.sentMessages[0].ReplyMarkup.(*models.ReplyKeyboardMarkup)
	if len(kb.Keyboard) != 2 || len(kb.Keyboard[0]) != 2 || len(kb.Keyboard[1]) != 2 ||
		kb.Keyboard[0][0].Text != ruMessages.btnRecordMeal ||
		kb.Keyboard[0][1].Text != ruMessages.btnRecordSnack ||
		kb.Keyboard[1][0].Text != ruMessages.btnHistory ||
		kb.Keyboard[1][1].Text != ruMessages.btnExportCSV {
		t.Fatalf("unexpected ru keyboard: %+v", kb.Keyboard)
	}

	// Meal recording in ru
	h.HandleUpdate(ctx, sender, msgUpdateLang(88, 88, "ru", ruMessages.btnRecordMeal))
	if sender.sentMessages[1].Text != ruMessages.stepBeforeText {
		t.Fatalf("ru stepBefore = %q, want %q", sender.sentMessages[1].Text, ruMessages.stepBeforeText)
	}
	h.HandleUpdate(ctx, sender, cbUpdateLang("r1", 88, 88, "ru", 11, "meal:before:4"))
	if !strings.Contains(sender.editedMsgs[0].Text, "Сытость до: 4/10") {
		t.Fatalf("ru stepAfter = %q", sender.editedMsgs[0].Text)
	}
	h.HandleUpdate(ctx, sender, cbUpdateLang("r2", 88, 88, "ru-RU", 11, "meal:after:4:8"))
	if sender.callbacks[len(sender.callbacks)-1].Text != ruMessages.cbSaved {
		t.Fatalf("ru cbSaved = %q", sender.callbacks[len(sender.callbacks)-1].Text)
	}
	if !strings.Contains(sender.editedMsgs[1].Text, "Приём пищи записан") {
		t.Fatalf("ru confirmation = %q", sender.editedMsgs[1].Text)
	}

	// Export in ru + invalid custom date range error in ru
	h.HandleUpdate(ctx, sender, msgUpdateLang(88, 88, "ru", ruMessages.btnExportCSV))
	if sender.sentMessages[2].Text != ruMessages.exportChoosePeriod {
		t.Fatalf("ru export prompt = %q", sender.sentMessages[2].Text)
	}
	h.HandleUpdate(ctx, sender, cbUpdateLang("r3", 88, 88, "ru", 12, "export:7d"))
	if len(sender.documents) != 1 || !strings.Contains(sender.documents[0].caption, "CSV за период:") {
		t.Fatalf("ru export doc caption = %+v", sender.documents)
	}

	h.HandleUpdate(ctx, sender, cbUpdateLang("r4", 88, 88, "ru", 12, "export:custom"))
	h.HandleUpdate(ctx, sender, msgUpdateLang(88, 88, "ru", "31.02.2026"))
	lastMsg := sender.sentMessages[len(sender.sentMessages)-1]
	if !strings.Contains(lastMsg.Text, "некорректная дата начала") {
		t.Fatalf("expected Russian invalid start date error, got %q", lastMsg.Text)
	}
}

func TestLocalizationEnglishRegionalAndFallback(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC)
	h, _, sender := newTestHandler(t, now)
	ctx := context.Background()

	// en-US -> English
	h.HandleUpdate(ctx, sender, msgUpdateLang(91, 91, "en-US", "/start"))
	if sender.sentMessages[0].Text != enMessages.welcomeText {
		t.Fatalf("en-US welcome = %q", sender.sentMessages[0].Text)
	}

	// Unsupported "de" -> English fallback
	h.HandleUpdate(ctx, sender, msgUpdateLang(92, 92, "de", "/start"))
	if sender.sentMessages[1].Text != enMessages.welcomeText {
		t.Fatalf("de fallback welcome = %q", sender.sentMessages[1].Text)
	}
	h.HandleUpdate(ctx, sender, cbUpdateLang("d1", 92, 92, "de", 11, "export:custom"))
	h.HandleUpdate(ctx, sender, msgUpdateLang(92, 92, "de", "24.11.2026 - 01.11.2026"))
	lastMsg := sender.sentMessages[len(sender.sentMessages)-1]
	if !strings.Contains(lastMsg.Text, "end date is before start date") {
		t.Fatalf("expected English fallback error, got %q", lastMsg.Text)
	}
}

func TestCrossLocaleReplyKeyboardMatching(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC)
	h, _, sender := newTestHandler(t, now)
	ctx := context.Background()

	// User has LanguageCode="en" but taps cached Russian record button -> replies in English.
	h.HandleUpdate(ctx, sender, msgUpdateLang(95, 95, "en", ruMessages.btnRecordMeal))
	if len(sender.sentMessages) != 1 || sender.sentMessages[0].Text != enMessages.stepBeforeText {
		t.Fatalf("expected English stepBeforeText, got %+v", sender.sentMessages)
	}

	// User has LanguageCode="ru" but taps cached English export button -> replies in Russian.
	h.HandleUpdate(ctx, sender, msgUpdateLang(96, 96, "ru", enMessages.btnExportCSV))
	if len(sender.sentMessages) != 2 || sender.sentMessages[1].Text != ruMessages.exportChoosePeriod {
		t.Fatalf("expected Russian exportChoosePeriod, got %+v", sender.sentMessages)
	}
}

type countErrStore struct {
	MealStore
}

func (s countErrStore) CountMealsSinceLastWeight(context.Context, int64) (int, error) {
	return 0, errors.New("count failed")
}

func TestWeighInLocalizationMessagesPopulated(t *testing.T) {
	for _, loc := range []Locale{LocaleEN, LocaleRU} {
		msgs := messagesFor(loc)
		if msgs.btnWeighIn == "" || msgs.weightPrompt == "" || msgs.weightInvalid == "" ||
			msgs.weightSaveError == "" || msgs.weightCancelledText == "" ||
			msgs.weightSavedConfirmation("24.11.2026 12:30", "72.5") == "" ||
			msgs.weightReportHeader == "" || msgs.weightPeriodPrevious == "" ||
			msgs.weightPeriod1Week == "" || msgs.weightPeriod1Month == "" ||
			msgs.weightPeriod3Months == "" || msgs.weightPeriodAllTime == "" ||
			msgs.weightReportLine("Previous", "20.11.2026", "-0.5", "73") == "" {
			t.Fatalf("locale %q has empty weigh-in message field", loc)
		}
	}
}

func TestPeriodicWeighInTriggerAndIsolation(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC)
	h, _, sender := newTestHandlerWithInterval(t, now, 3)
	h.now = func() time.Time {
		now = now.Add(time.Minute)
		return now
	}
	ctx := context.Background()

	saveMeal := func(userID int64, msgID int) tgbot.EditMessageTextParams {
		h.HandleUpdate(ctx, sender, cbUpdate(fmt.Sprintf("cb-%d-%d", userID, msgID), userID, userID, msgID, "meal:after:3:7"))
		return sender.editedMsgs[len(sender.editedMsgs)-1]
	}

	// Meals 1 and 2 for user 10: no weigh-in button.
	if edit := saveMeal(10, 101); edit.ReplyMarkup != nil {
		t.Fatalf("meal 1 should not attach ReplyMarkup, got %#v", edit.ReplyMarkup)
	}
	if edit := saveMeal(10, 102); edit.ReplyMarkup != nil {
		t.Fatalf("meal 2 should not attach ReplyMarkup, got %#v", edit.ReplyMarkup)
	}

	// Different user saving a meal does not trigger weigh-in for user 10 or user 20.
	if edit := saveMeal(20, 201); edit.ReplyMarkup != nil {
		t.Fatalf("user 20 meal 1 should not attach ReplyMarkup, got %#v", edit.ReplyMarkup)
	}

	// Meal 3 for user 10: triggers weigh-in button.
	edit3 := saveMeal(10, 103)
	kb, ok := edit3.ReplyMarkup.(*models.InlineKeyboardMarkup)
	if !ok || len(kb.InlineKeyboard) != 1 || len(kb.InlineKeyboard[0]) != 1 {
		t.Fatalf("meal 3 expected single inline weigh-in button, got %#v", edit3.ReplyMarkup)
	}
	btn := kb.InlineKeyboard[0][0]
	if btn.Text != enMessages.btnWeighIn || btn.CallbackData != "weight:start" {
		t.Fatalf("unexpected weigh-in button: %+v", btn)
	}

	// Meal 4 (user did not weigh in on meal 3): weigh-in button still appears.
	edit4 := saveMeal(10, 104)
	if _, ok := edit4.ReplyMarkup.(*models.InlineKeyboardMarkup); !ok {
		t.Fatalf("meal 4 expected weigh-in inline button while overdue, got %#v", edit4.ReplyMarkup)
	}

	// Starting and cancelling weigh-in does not reset the counter.
	h.HandleUpdate(ctx, sender, cbUpdate("w-start-cancel", 10, 10, 104, "weight:start"))
	h.HandleUpdate(ctx, sender, cbUpdate("w-cancel", 10, 10, 104, "weight:cancel"))

	// Meal 5: weigh-in button still appears.
	edit5 := saveMeal(10, 105)
	if _, ok := edit5.ReplyMarkup.(*models.InlineKeyboardMarkup); !ok {
		t.Fatalf("meal 5 expected weigh-in inline button after cancelled weigh-in, got %#v", edit5.ReplyMarkup)
	}

	// User weighs in after meal 5.
	h.HandleUpdate(ctx, sender, cbUpdate("w-start-save", 10, 10, 105, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(10, 10, "72.5"))

	// Meals 6 and 7 (1 and 2 meals after weigh-in): no button (even though meal 6 is a multiple of 3).
	if edit := saveMeal(10, 106); edit.ReplyMarkup != nil {
		t.Fatalf("meal 6 (1st after weigh-in) should not attach ReplyMarkup, got %#v", edit.ReplyMarkup)
	}
	if edit := saveMeal(10, 107); edit.ReplyMarkup != nil {
		t.Fatalf("meal 7 (2nd after weigh-in) should not attach ReplyMarkup, got %#v", edit.ReplyMarkup)
	}

	// Meal 8 (3rd meal after weigh-in on meal 5): triggers weigh-in button again.
	edit8 := saveMeal(10, 108)
	if _, ok := edit8.ReplyMarkup.(*models.InlineKeyboardMarkup); !ok {
		t.Fatalf("meal 8 (3rd after weigh-in) expected weigh-in inline button, got %#v", edit8.ReplyMarkup)
	}
}

func TestPeriodicWeighInCountMealsErrorFallback(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC)
	_, baseStore, sender := newTestHandlerWithInterval(t, now, 1)
	loc := time.FixedZone("UTC+2", 2*3600)
	h := NewHandler(countErrStore{MealStore: baseStore}, loc, 1)
	h.now = func() time.Time { return now }

	ctx := context.Background()
	h.HandleUpdate(ctx, sender, cbUpdate("cb-err", 33, 33, 301, "meal:after:4:8"))

	if len(sender.editedMsgs) != 1 {
		t.Fatalf("expected 1 confirmation edit, got %d", len(sender.editedMsgs))
	}
	edit := sender.editedMsgs[0]
	if !strings.Contains(edit.Text, "Meal recorded") {
		t.Fatalf("expected meal confirmation text, got %q", edit.Text)
	}
	if edit.ReplyMarkup != nil {
		t.Fatalf("expected nil ReplyMarkup when CountMeals fails, got %#v", edit.ReplyMarkup)
	}
}

func TestWeighInFlowValidationAndPersistence(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC) // 12:30 UTC+2
	h, store, sender := newTestHandlerWithInterval(t, now, 1)
	ctx := context.Background()

	// Tap weigh-in button -> enters awaitingWeight and shows prompt with cancel button.
	h.HandleUpdate(ctx, sender, cbUpdate("w1", 40, 40, 401, "weight:start"))
	if !h.isAwaitingWeight(40) {
		t.Fatal("expected user 40 to be awaitingWeight after weight:start")
	}
	promptEdit := sender.editedMsgs[len(sender.editedMsgs)-1]
	if promptEdit.Text != enMessages.weightPrompt {
		t.Fatalf("prompt text = %q, want %q", promptEdit.Text, enMessages.weightPrompt)
	}
	cancelKB, ok := promptEdit.ReplyMarkup.(*models.InlineKeyboardMarkup)
	if !ok || len(cancelKB.InlineKeyboard) != 1 || cancelKB.InlineKeyboard[0][0].CallbackData != "weight:cancel" {
		t.Fatalf("unexpected weight prompt keyboard: %#v", promptEdit.ReplyMarkup)
	}

	// Invalid inputs keep awaitingWeight and save nothing.
	for _, bad := range []string{"abc", "0", "-10", "501", "72.5.1", "kg"} {
		h.HandleUpdate(ctx, sender, msgUpdate(40, 40, bad))
		if !h.isAwaitingWeight(40) {
			t.Fatalf("expected awaitingWeight to remain true for invalid input %q", bad)
		}
		lastMsg := sender.sentMessages[len(sender.sentMessages)-1]
		if lastMsg.Text != enMessages.weightInvalid {
			t.Fatalf("invalid input %q message = %q, want %q", bad, lastMsg.Text, enMessages.weightInvalid)
		}
	}

	// Valid inputs with dot, comma, and kg/кг suffixes.
	validCases := []struct {
		input string
		want  float64
		text  string
	}{
		{"72.5", 72.5, "72.5 kg"},
		{"71,25", 71.25, "71.25 kg"},
		{"70.5 kg", 70.5, "70.5 kg"},
		{"69,8 кг", 69.8, "69.8 kg"},
	}
	for i, tc := range validCases {
		if i > 0 {
			h.HandleUpdate(ctx, sender, cbUpdate(fmt.Sprintf("w-start-%d", i), 40, 40, 401+i, "weight:start"))
		}
		h.HandleUpdate(ctx, sender, msgUpdate(40, 40, tc.input))
		if h.isAwaitingWeight(40) {
			t.Fatalf("expected awaitingWeight to clear after valid input %q", tc.input)
		}
		lastMsg := sender.sentMessages[len(sender.sentMessages)-1]
		if !strings.Contains(lastMsg.Text, "24.11.2026 12:30") || !strings.Contains(lastMsg.Text, tc.text) {
			t.Fatalf("unexpected confirmation for %q: %q", tc.input, lastMsg.Text)
		}
	}

	weights, err := store.ListWeights(ctx, 40, nil, nil)
	if err != nil {
		t.Fatalf("ListWeights: %v", err)
	}
	if len(weights) != len(validCases) {
		t.Fatalf("len(weights) = %d, want %d", len(weights), len(validCases))
	}
	for i, tc := range validCases {
		if weights[i].WeightKg != tc.want {
			t.Errorf("weights[%d].WeightKg = %v, want %v", i, weights[i].WeightKg, tc.want)
		}
	}
}

func TestWeighInCancellationAndStateMutualExclusion(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC)
	h, store, sender := newTestHandlerWithInterval(t, now, 1)
	ctx := context.Background()

	// Inline cancel button clears awaitingWeight.
	h.HandleUpdate(ctx, sender, cbUpdate("c1", 50, 50, 501, "weight:start"))
	h.HandleUpdate(ctx, sender, cbUpdate("c2", 50, 50, 501, "weight:cancel"))
	if h.isAwaitingWeight(50) {
		t.Fatal("expected weight:cancel to clear awaitingWeight")
	}
	if sender.editedMsgs[len(sender.editedMsgs)-1].Text != enMessages.weightCancelledText {
		t.Fatalf("unexpected cancel text: %q", sender.editedMsgs[len(sender.editedMsgs)-1].Text)
	}

	// /cancel clears awaitingWeight.
	h.HandleUpdate(ctx, sender, cbUpdate("c3", 50, 50, 502, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(50, 50, "/cancel"))
	if h.isAwaitingWeight(50) {
		t.Fatal("expected /cancel to clear awaitingWeight")
	}

	// Main menu button clears awaitingWeight.
	h.HandleUpdate(ctx, sender, cbUpdate("c4", 50, 50, 503, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(50, 50, enMessages.btnRecordMeal))
	if h.isAwaitingWeight(50) {
		t.Fatal("expected Record meal button to clear awaitingWeight")
	}

	// Mutual exclusion with awaitingRange.
	h.HandleUpdate(ctx, sender, cbUpdate("c5", 50, 50, 504, "export:custom"))
	if !h.isAwaitingRange(50) {
		t.Fatal("expected awaitingRange to be true")
	}
	h.HandleUpdate(ctx, sender, cbUpdate("c6", 50, 50, 505, "weight:start"))
	if h.isAwaitingRange(50) || !h.isAwaitingWeight(50) {
		t.Fatalf("expected awaitingWeight=true and awaitingRange=false, got weight=%v range=%v", h.isAwaitingWeight(50), h.isAwaitingRange(50))
	}
	h.HandleUpdate(ctx, sender, cbUpdate("c7", 50, 50, 506, "export:custom"))
	if !h.isAwaitingRange(50) || h.isAwaitingWeight(50) {
		t.Fatalf("expected awaitingRange=true and awaitingWeight=false, got range=%v weight=%v", h.isAwaitingRange(50), h.isAwaitingWeight(50))
	}

	weights, err := store.ListWeights(ctx, 50, nil, nil)
	if err != nil {
		t.Fatalf("ListWeights: %v", err)
	}
	if len(weights) != 0 {
		t.Fatalf("expected 0 saved weights after cancellations, got %d", len(weights))
	}
}

func TestWeighInLocalizationRussian(t *testing.T) {
	now := time.Date(2026, 11, 24, 10, 30, 0, 0, time.UTC)
	h, _, sender := newTestHandlerWithInterval(t, now, 1)
	ctx := context.Background()

	// 1st meal triggers Russian weigh-in button.
	h.HandleUpdate(ctx, sender, cbUpdateLang("ru1", 60, 60, "ru-RU", 601, "meal:after:3:8"))
	edit := sender.editedMsgs[len(sender.editedMsgs)-1]
	kb, ok := edit.ReplyMarkup.(*models.InlineKeyboardMarkup)
	if !ok || kb.InlineKeyboard[0][0].Text != ruMessages.btnWeighIn {
		t.Fatalf("expected Russian weigh-in button, got %#v", edit.ReplyMarkup)
	}

	// Start weigh-in in Russian.
	h.HandleUpdate(ctx, sender, cbUpdateLang("ru2", 60, 60, "ru", 601, "weight:start"))
	if sender.editedMsgs[len(sender.editedMsgs)-1].Text != ruMessages.weightPrompt {
		t.Fatalf("expected Russian weightPrompt, got %q", sender.editedMsgs[len(sender.editedMsgs)-1].Text)
	}

	// Invalid weight in Russian.
	h.HandleUpdate(ctx, sender, msgUpdateLang(60, 60, "ru", "abc"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != ruMessages.weightInvalid {
		t.Fatalf("expected Russian weightInvalid, got %q", sender.sentMessages[len(sender.sentMessages)-1].Text)
	}

	// Valid weight in Russian (includes satiety stats table, so sent as Rich Message).
	h.HandleUpdate(ctx, sender, msgUpdateLang(60, 60, "ru", "68,4"))
	if len(sender.sentRichMessages) == 0 {
		t.Fatal("expected Russian weight confirmation via SendRichMessage")
	}
	lastRich := sender.sentRichMessages[len(sender.sentRichMessages)-1].RichMessage.Markdown
	if !strings.Contains(lastRich, "Вес записан") || !strings.Contains(lastRich, "68.4 кг") {
		t.Fatalf("expected Russian weight confirmation, got %q", lastRich)
	}

	// Cancel in Russian.
	h.HandleUpdate(ctx, sender, cbUpdateLang("ru3", 60, 60, "ru", 602, "weight:start"))
	h.HandleUpdate(ctx, sender, cbUpdateLang("ru4", 60, 60, "ru", 602, "weight:cancel"))
	if sender.editedMsgs[len(sender.editedMsgs)-1].Text != ruMessages.weightCancelledText {
		t.Fatalf("expected Russian weightCancelledText, got %q", sender.editedMsgs[len(sender.editedMsgs)-1].Text)
	}
}

func newAdminTestHandler(t *testing.T, clock *time.Time, passphrase string, ttl time.Duration, version string) (*Handler, *mockSender) {
	t.Helper()
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "admin_test.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	var opts []HandlerOption
	if passphrase != "" || ttl > 0 {
		opts = append(opts, WithAdmin(passphrase, ttl))
	}
	if version != "" {
		opts = append(opts, WithVersion(version))
	}
	h := NewHandler(store, time.UTC, config.DefaultWeighInInterval, opts...)
	h.now = func() time.Time { return *clock }
	return h, &mockSender{nextMsgID: 100}
}

func TestAdminPassphraseAuthDeleteHelpVersionAndExpiration(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	h, sender := newAdminTestHandler(t, &now, "open-sesame", 10*time.Minute, "v1.2.3")
	ctx := context.Background()

	// Non-admin /help gets standard welcome, /version gets unknownInputHint.
	h.HandleUpdate(ctx, sender, msgUpdate(10, 10, "/help"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != enMessages.welcomeText {
		t.Fatalf("non-admin /help = %q, want welcomeText", sender.sentMessages[len(sender.sentMessages)-1].Text)
	}
	h.HandleUpdate(ctx, sender, msgUpdate(10, 10, "/version"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != enMessages.unknownInputHint {
		t.Fatalf("non-admin /version = %q, want unknownInputHint", sender.sentMessages[len(sender.sentMessages)-1].Text)
	}

	// User 10 sends passphrase with surrounding whitespace.
	passMsg := msgUpdate(10, 10, "  open-sesame  ")
	passMsg.Message.ID = 777
	h.HandleUpdate(ctx, sender, passMsg)

	if len(sender.deletedMsgs) != 1 {
		t.Fatalf("deletedMsgs count = %d, want 1", len(sender.deletedMsgs))
	}
	if sender.deletedMsgs[0].ChatID != int64(10) || sender.deletedMsgs[0].MessageID != 777 {
		t.Fatalf("deletedMsgs[0] = %+v, want chatID=10 msgID=777", sender.deletedMsgs[0])
	}
	grantMsg := sender.sentMessages[len(sender.sentMessages)-1].Text
	if !strings.Contains(grantMsg, "10m0s") || !strings.Contains(grantMsg, "/help") {
		t.Fatalf("grant confirmation = %q, want TTL and /help", grantMsg)
	}

	// Active admin /help lists admin commands including /help and /version.
	h.HandleUpdate(ctx, sender, msgUpdate(10, 10, "/help"))
	helpMsg := sender.sentMessages[len(sender.sentMessages)-1].Text
	if helpMsg != enMessages.adminHelpText || !strings.Contains(helpMsg, "/version") || !strings.Contains(helpMsg, "/help") {
		t.Fatalf("admin /help = %q, want adminHelpText", helpMsg)
	}

	// Active admin /version returns tagged version.
	h.HandleUpdate(ctx, sender, msgUpdate(10, 10, "/version"))
	verMsg := sender.sentMessages[len(sender.sentMessages)-1].Text
	if verMsg != enMessages.adminVersion("v1.2.3") {
		t.Fatalf("admin /version = %q, want %q", verMsg, enMessages.adminVersion("v1.2.3"))
	}

	// User 20 is NOT admin (per-user isolation).
	h.HandleUpdate(ctx, sender, msgUpdate(20, 20, "/help"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != enMessages.welcomeText {
		t.Fatalf("user 20 /help = %q, want welcomeText", sender.sentMessages[len(sender.sentMessages)-1].Text)
	}
	h.HandleUpdate(ctx, sender, msgUpdate(20, 20, "/version"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != enMessages.unknownInputHint {
		t.Fatalf("user 20 /version = %q, want unknownInputHint", sender.sentMessages[len(sender.sentMessages)-1].Text)
	}

	// Advance 8 minutes and re-enter passphrase to refresh session.
	now = now.Add(8 * time.Minute)
	refreshMsg := msgUpdate(10, 10, "open-sesame")
	refreshMsg.Message.ID = 778
	h.HandleUpdate(ctx, sender, refreshMsg)
	if len(sender.deletedMsgs) != 2 || sender.deletedMsgs[1].MessageID != 778 {
		t.Fatalf("expected refresh passphrase message 778 deleted, got %+v", sender.deletedMsgs)
	}

	// Advance 5 minutes (13m total, 5m after refresh) -> still admin.
	now = now.Add(5 * time.Minute)
	h.HandleUpdate(ctx, sender, msgUpdate(10, 10, "/version"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != enMessages.adminVersion("v1.2.3") {
		t.Fatalf("expected refreshed admin session to remain active")
	}

	// Advance another 5 minutes (exact 10m after refresh) -> expired.
	now = now.Add(5 * time.Minute)
	h.HandleUpdate(ctx, sender, msgUpdate(10, 10, "/help"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != enMessages.welcomeText {
		t.Fatalf("expired admin /help = %q, want welcomeText", sender.sentMessages[len(sender.sentMessages)-1].Text)
	}
	h.HandleUpdate(ctx, sender, msgUpdate(10, 10, "/version"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != enMessages.unknownInputHint {
		t.Fatalf("expired admin /version = %q, want unknownInputHint", sender.sentMessages[len(sender.sentMessages)-1].Text)
	}
}

func TestAdminPassphraseDeleteFailureToleranceAndDefaultDevVersion(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	h, sender := newAdminTestHandler(t, &now, "secret123", 15*time.Minute, "")
	sender.deleteErr = errors.New("message can't be deleted")
	ctx := context.Background()

	h.HandleUpdate(ctx, sender, msgUpdate(11, 11, "secret123"))
	if len(sender.deletedMsgs) != 1 {
		t.Fatalf("expected DeleteMessage to be attempted")
	}
	if !strings.Contains(sender.sentMessages[len(sender.sentMessages)-1].Text, "Admin access granted") {
		t.Fatalf("expected admin grant despite delete error, got %q", sender.sentMessages[len(sender.sentMessages)-1].Text)
	}

	h.HandleUpdate(ctx, sender, msgUpdate(11, 11, "/version"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != enMessages.adminVersion("dev") {
		t.Fatalf("default /version = %q, want %q", sender.sentMessages[len(sender.sentMessages)-1].Text, enMessages.adminVersion("dev"))
	}
}

func TestAdminPassphrasePreemptsPendingInput(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	h, sender := newAdminTestHandler(t, &now, "secret-pass", 15*time.Minute, "v2.0.0")
	ctx := context.Background()

	// Put user in awaitingWeight state.
	h.setAwaitingWeight(12, true)
	h.HandleUpdate(ctx, sender, msgUpdate(12, 12, "secret-pass"))

	if len(sender.deletedMsgs) != 1 {
		t.Fatalf("expected passphrase message deleted while awaiting weight")
	}
	if h.isAwaitingWeight(12) {
		t.Fatalf("expected awaitingWeight cleared after passphrase auth")
	}
	if !h.isAdmin(12) {
		t.Fatalf("expected user 12 to be granted admin")
	}

	// Put user in awaitingRange state.
	h.setAwaitingRange(12, true)
	h.HandleUpdate(ctx, sender, msgUpdate(12, 12, "secret-pass"))
	if h.isAwaitingRange(12) {
		t.Fatalf("expected awaitingRange cleared after passphrase auth")
	}
}

func TestAdminDisabledWhenPassphraseEmpty(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	h, sender := newAdminTestHandler(t, &now, "", 15*time.Minute, "v1.0.0")
	ctx := context.Background()

	h.HandleUpdate(ctx, sender, msgUpdate(13, 13, ""))
	h.HandleUpdate(ctx, sender, msgUpdate(13, 13, "   "))
	if len(sender.deletedMsgs) != 0 {
		t.Fatalf("expected 0 deleted messages when admin passphrase is empty, got %d", len(sender.deletedMsgs))
	}
	if h.isAdmin(13) {
		t.Fatalf("expected user 13 not to be admin when passphrase is empty")
	}
}

func TestAdminLocalizationRussian(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	h, sender := newAdminTestHandler(t, &now, "ru-secret", 5*time.Minute, "v1.5.0")
	ctx := context.Background()

	h.HandleUpdate(ctx, sender, msgUpdateLang(14, 14, "ru", "ru-secret"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != ruMessages.adminAccessGranted((5 * time.Minute).String()) {
		t.Fatalf("ru grant = %q, want %q", sender.sentMessages[len(sender.sentMessages)-1].Text, ruMessages.adminAccessGranted((5 * time.Minute).String()))
	}

	h.HandleUpdate(ctx, sender, msgUpdateLang(14, 14, "ru", "/help"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != ruMessages.adminHelpText {
		t.Fatalf("ru /help = %q, want %q", sender.sentMessages[len(sender.sentMessages)-1].Text, ruMessages.adminHelpText)
	}

	h.HandleUpdate(ctx, sender, msgUpdateLang(14, 14, "ru", "/version"))
	if sender.sentMessages[len(sender.sentMessages)-1].Text != ruMessages.adminVersion("v1.5.0") {
		t.Fatalf("ru /version = %q, want %q", sender.sentMessages[len(sender.sentMessages)-1].Text, ruMessages.adminVersion("v1.5.0"))
	}
}

func seedMeals(t *testing.T, store *storage.SQLiteStore, userID int64, count int, base time.Time) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < count; i++ {
		if _, err := store.SaveMeal(ctx, storage.Meal{
			UserID:        userID,
			RecordedAt:    base.Add(time.Duration(i) * time.Hour),
			SatietyBefore: 4,
			SatietyAfter:  7,
		}); err != nil {
			t.Fatalf("seed meal #%d: %v", i, err)
		}
	}
}

func TestNextMealTargetPromptThreshold(t *testing.T) {
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	now := base.Add(25 * time.Hour)
	h, store, sender := newTestHandlerWithInterval(t, now, 100)
	ctx := context.Background()

	// Seed 19 meals; saving the 20th must NOT trigger the next-meal target prompt.
	seedMeals(t, store, 50, 19, base)

	h.HandleUpdate(ctx, sender, cbUpdate("cb-20", 50, 50, 200, "meal:after:3:7"))
	if len(sender.sentMessages) != 0 {
		t.Fatalf("expected no next-target prompt at 20 meals, got %d messages", len(sender.sentMessages))
	}

	// Saving the 21st meal (> 20) MUST trigger the next-meal target prompt.
	h.now = func() time.Time { return now.Add(time.Hour) }
	h.HandleUpdate(ctx, sender, cbUpdate("cb-21", 50, 50, 201, "meal:after:4:8"))
	if len(sender.sentMessages) != 1 {
		t.Fatalf("expected 1 next-target prompt at 21 meals, got %d", len(sender.sentMessages))
	}
	prompt := sender.sentMessages[0]
	if prompt.Text != enMessages.nextTargetPrompt {
		t.Fatalf("prompt text = %q, want %q", prompt.Text, enMessages.nextTargetPrompt)
	}
	kb, ok := prompt.ReplyMarkup.(*models.InlineKeyboardMarkup)
	if !ok || len(kb.InlineKeyboard) != 3 {
		t.Fatalf("expected 3-row inline keyboard (1-5, 6-10, skip), got %#v", prompt.ReplyMarkup)
	}
	if kb.InlineKeyboard[2][0].CallbackData != "meal:target:skip" {
		t.Fatalf("skip callback = %q, want meal:target:skip", kb.InlineKeyboard[2][0].CallbackData)
	}
}

func TestNextMealTargetSaveAndCompareOutcomes(t *testing.T) {
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	now := base.Add(30 * time.Hour)
	h, store, sender := newTestHandlerWithInterval(t, now, 100)
	ctx := context.Background()

	seedMeals(t, store, 51, 20, base)

	// Meal #21 saved -> triggers prompt.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-m21", 51, 51, 301, "meal:after:3:7"))
	kb := sender.sentMessages[0].ReplyMarkup.(*models.InlineKeyboardMarkup)
	// Button "4" is index 3 in row 0.
	target4CB := kb.InlineKeyboard[0][3].CallbackData

	// User picks target 4 for next meal.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-t21", 51, 51, 401, target4CB))
	lastEdit := sender.editedMsgs[len(sender.editedMsgs)-1]
	if lastEdit.Text != enMessages.nextTargetSaved(4) {
		t.Fatalf("target saved edit = %q, want %q", lastEdit.Text, enMessages.nextTargetSaved(4))
	}

	// Meal #22: actual before = 2 (< planned 4 -> hungrier than planned).
	h.now = func() time.Time { return now.Add(time.Hour) }
	h.HandleUpdate(ctx, sender, cbUpdate("cb-m22", 51, 51, 302, "meal:after:2:7"))
	m22Edit := sender.editedMsgs[len(sender.editedMsgs)-1].Text
	if !strings.Contains(m22Edit, enMessages.nextTargetComparison(4, 2)) {
		t.Fatalf("meal 22 confirmation missing hungrier comparison:\n%s", m22Edit)
	}

	// Set target 4 on meal #22, then Meal #23: actual before = 4 (exact match).
	kb22 := sender.sentMessages[len(sender.sentMessages)-1].ReplyMarkup.(*models.InlineKeyboardMarkup)
	h.HandleUpdate(ctx, sender, cbUpdate("cb-t22", 51, 51, 402, kb22.InlineKeyboard[0][3].CallbackData))
	h.now = func() time.Time { return now.Add(2 * time.Hour) }
	h.HandleUpdate(ctx, sender, cbUpdate("cb-m23", 51, 51, 303, "meal:after:4:8"))
	m23Edit := sender.editedMsgs[len(sender.editedMsgs)-1].Text
	if !strings.Contains(m23Edit, enMessages.nextTargetComparison(4, 4)) {
		t.Fatalf("meal 23 confirmation missing exact match comparison:\n%s", m23Edit)
	}

	// Set target 4 on meal #23, then Meal #24: actual before = 6 (> planned 4 -> less hungry).
	kb23 := sender.sentMessages[len(sender.sentMessages)-1].ReplyMarkup.(*models.InlineKeyboardMarkup)
	h.HandleUpdate(ctx, sender, cbUpdate("cb-t23", 51, 51, 403, kb23.InlineKeyboard[0][3].CallbackData))
	h.now = func() time.Time { return now.Add(3 * time.Hour) }
	h.HandleUpdate(ctx, sender, cbUpdate("cb-m24", 51, 51, 304, "meal:after:6:8"))
	m24Edit := sender.editedMsgs[len(sender.editedMsgs)-1].Text
	if !strings.Contains(m24Edit, enMessages.nextTargetComparison(4, 6)) {
		t.Fatalf("meal 24 confirmation missing less hungry comparison:\n%s", m24Edit)
	}

	// Skip target on meal #24 -> Meal #25 must NOT show a comparison.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-t24-skip", 51, 51, 404, "meal:target:skip"))
	if sender.editedMsgs[len(sender.editedMsgs)-1].Text != enMessages.nextTargetSkipped {
		t.Fatalf("skip edit = %q, want %q", sender.editedMsgs[len(sender.editedMsgs)-1].Text, enMessages.nextTargetSkipped)
	}
	h.now = func() time.Time { return now.Add(4 * time.Hour) }
	h.HandleUpdate(ctx, sender, cbUpdate("cb-m25", 51, 51, 305, "meal:after:5:8"))
	m25Edit := sender.editedMsgs[len(sender.editedMsgs)-1].Text
	if strings.Contains(m25Edit, "🎯") {
		t.Fatalf("meal 25 should not have comparison after skipped target:\n%s", m25Edit)
	}
}

func TestNextMealTargetLocalizationRussian(t *testing.T) {
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	now := base.Add(30 * time.Hour)
	h, store, sender := newTestHandlerWithInterval(t, now, 100)
	ctx := context.Background()

	seedMeals(t, store, 52, 20, base)

	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-ru-21", 52, 52, "ru", 501, "meal:after:3:7"))
	if len(sender.sentMessages) != 1 || sender.sentMessages[0].Text != ruMessages.nextTargetPrompt {
		t.Fatalf("ru prompt = %+v, want %q", sender.sentMessages, ruMessages.nextTargetPrompt)
	}
	kb := sender.sentMessages[0].ReplyMarkup.(*models.InlineKeyboardMarkup)
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-ru-t21", 52, 52, "ru", 601, kb.InlineKeyboard[0][4].CallbackData))
	if sender.editedMsgs[len(sender.editedMsgs)-1].Text != ruMessages.nextTargetSaved(5) {
		t.Fatalf("ru saved = %q, want %q", sender.editedMsgs[len(sender.editedMsgs)-1].Text, ruMessages.nextTargetSaved(5))
	}

	h.now = func() time.Time { return now.Add(time.Hour) }
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-ru-22", 52, 52, "ru", 502, "meal:after:3:8"))
	m22Edit := sender.editedMsgs[len(sender.editedMsgs)-1].Text
	if !strings.Contains(m22Edit, ruMessages.nextTargetComparison(5, 3)) {
		t.Fatalf("ru comparison missing:\n%s", m22Edit)
	}
}

type listWeightsErrStore struct {
	MealStore
}

func (s listWeightsErrStore) ListWeights(context.Context, int64, *time.Time, *time.Time) ([]storage.Weight, error) {
	return nil, errors.New("list weights failed")
}

func TestWeightReportAfterWeighInAllPeriods(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC) // 12:00 UTC+2
	h, store, sender := newTestHandlerWithInterval(t, now, 1)
	ctx := context.Background()

	seed := []storage.Weight{
		// All-time earliest (~6 months ago)
		{UserID: 70, RecordedAt: time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC), WeightKg: 80.0},
		// 3 months ago (Sep 11 -> Sep 10 is 1d away, within ±14d)
		{UserID: 70, RecordedAt: time.Date(2026, 9, 10, 9, 0, 0, 0, time.UTC), WeightKg: 76.2},
		// 1 month ago (Nov 11 -> Nov 12 is 1d away, within ±7d)
		{UserID: 70, RecordedAt: time.Date(2026, 11, 12, 9, 0, 0, 0, time.UTC), WeightKg: 73.8},
		// 1 week ago (Dec 4 -> Dec 5 is 1d away, within ±3d)
		{UserID: 70, RecordedAt: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC), WeightKg: 72.1},
		// Previous (3 days ago, Dec 8)
		{UserID: 70, RecordedAt: time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC), WeightKg: 72.0},
		// Another user's weight must not leak into user 70's report.
		{UserID: 71, RecordedAt: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), WeightKg: 55.0},
	}
	for _, w := range seed {
		if _, err := store.SaveWeight(ctx, w); err != nil {
			t.Fatalf("SaveWeight seed: %v", err)
		}
	}

	h.HandleUpdate(ctx, sender, cbUpdate("wr-1", 70, 70, 701, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(70, 70, "72.0"))

	got := sender.sentMessages[len(sender.sentMessages)-1].Text
	wantLines := []string{
		"✅ Weight recorded (11.12.2026 12:00): 72 kg",
		"📈 Weight change:",
		"• Previous (08.12.2026): 0 kg (from 72 kg)",
		"• 1 week (05.12.2026): -0.1 kg (from 72.1 kg)",
		"• 1 month (12.11.2026): -1.8 kg (from 73.8 kg)",
		"• 3 months (10.09.2026): -4.2 kg (from 76.2 kg)",
		"• All time (01.06.2026): -8 kg (from 80 kg)",
	}
	for _, want := range wantLines {
		if !strings.Contains(got, want) {
			t.Errorf("report missing %q\nfull message:\n%s", want, got)
		}
	}
	if strings.Contains(got, "55") {
		t.Errorf("report leaked another user's weight:\n%s", got)
	}
}

func TestWeightReportFirstAndPartialHistoryAndPositiveDelta(t *testing.T) {
	base := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)
	now := base
	h, _, sender := newTestHandlerWithInterval(t, now, 1)
	h.now = func() time.Time { return now }
	ctx := context.Background()

	// 1st weigh-in: no report section.
	h.HandleUpdate(ctx, sender, cbUpdate("wp-1", 72, 72, 721, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(72, 72, "70.0"))
	msg1 := sender.sentMessages[len(sender.sentMessages)-1].Text
	if strings.Contains(msg1, enMessages.weightReportHeader) {
		t.Fatalf("first weigh-in should not include report:\n%s", msg1)
	}

	// 2nd weigh-in (10 days later): Previous only (10d is outside 7d±3d? Wait: 10-7=3d, exact boundary -> includes 1 week; omits 1m, 3m, and All time since only 1 prior).
	now = base.AddDate(0, 0, 12) // 12 days later: outside 1 week tolerance (±3d), so only Previous.
	h.HandleUpdate(ctx, sender, cbUpdate("wp-2", 72, 72, 722, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(72, 72, "70.5"))
	msg2 := sender.sentMessages[len(sender.sentMessages)-1].Text
	if !strings.Contains(msg2, "• Previous (25.11.2026): +0.5 kg (from 70 kg)") {
		t.Fatalf("2nd weigh-in missing positive Previous delta:\n%s", msg2)
	}
	for _, absent := range []string{enMessages.weightPeriod1Week, enMessages.weightPeriod1Month, enMessages.weightPeriod3Months, enMessages.weightPeriodAllTime} {
		if strings.Contains(msg2, absent) {
			t.Errorf("2nd weigh-in should omit %q:\n%s", absent, msg2)
		}
	}

	// 3rd weigh-in (7 days after 2nd): shows Previous, 1 week, and All time; omits 1 month and 3 months.
	now = now.AddDate(0, 0, 7)
	h.HandleUpdate(ctx, sender, cbUpdate("wp-3", 72, 72, 723, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(72, 72, "71.25"))
	msg3 := sender.sentMessages[len(sender.sentMessages)-1].Text
	for _, want := range []string{
		"• Previous (07.12.2026): +0.75 kg (from 70.5 kg)",
		"• 1 week (07.12.2026): +0.75 kg (from 70.5 kg)",
		"• All time (25.11.2026): +1.25 kg (from 70 kg)",
	} {
		if !strings.Contains(msg3, want) {
			t.Errorf("3rd weigh-in missing %q:\n%s", want, msg3)
		}
	}
	for _, absent := range []string{enMessages.weightPeriod1Month, enMessages.weightPeriod3Months} {
		if strings.Contains(msg3, absent) {
			t.Errorf("3rd weigh-in should omit %q:\n%s", absent, msg3)
		}
	}
}

func TestWeightReportLocalizationRussian(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandlerWithInterval(t, now, 1)
	ctx := context.Background()

	for _, w := range []storage.Weight{
		{UserID: 73, RecordedAt: time.Date(2026, 9, 11, 10, 0, 0, 0, time.UTC), WeightKg: 75.0},
		{UserID: 73, RecordedAt: time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC), WeightKg: 73.5},
		{UserID: 73, RecordedAt: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC), WeightKg: 72.5},
	} {
		if _, err := store.SaveWeight(ctx, w); err != nil {
			t.Fatalf("SaveWeight: %v", err)
		}
	}

	h.HandleUpdate(ctx, sender, cbUpdateLang("wru-1", 73, 73, "ru", 731, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdateLang(73, 73, "ru", "72,0"))

	got := sender.sentMessages[len(sender.sentMessages)-1].Text
	for _, want := range []string{
		"✅ Вес записан (11.12.2026 12:00): 72 кг",
		"📈 Изменение веса:",
		"• С прошлого (04.12.2026): -0.5 кг (было 72.5 кг)",
		"• За неделю (04.12.2026): -0.5 кг (было 72.5 кг)",
		"• За месяц (11.11.2026): -1.5 кг (было 73.5 кг)",
		"• За 3 месяца (11.09.2026): -3 кг (было 75 кг)",
		"• За всё время (11.09.2026): -3 кг (было 75 кг)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("ru report missing %q\nfull message:\n%s", want, got)
		}
	}
}

func TestWeightReportListErrorFallback(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	_, baseStore, sender := newTestHandlerWithInterval(t, now, 1)
	loc := time.FixedZone("UTC+2", 2*3600)
	h := NewHandler(listWeightsErrStore{MealStore: baseStore}, loc, 1)
	h.now = func() time.Time { return now }

	ctx := context.Background()
	h.HandleUpdate(ctx, sender, cbUpdate("werr-1", 74, 74, 741, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(74, 74, "72.5"))

	got := sender.sentMessages[len(sender.sentMessages)-1].Text
	want := enMessages.weightSavedConfirmation("11.12.2026 12:00", "72.5")
	if got != want {
		t.Fatalf("fallback confirmation = %q, want %q", got, want)
	}
}

type listMealsErrStore struct {
	MealStore
}

func (listMealsErrStore) ListMeals(context.Context, int64, *time.Time, *time.Time) ([]storage.Meal, error) {
	return nil, errors.New("simulated meals db error")
}

func TestStatsCommandENAndRUAndIsolation(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, now)
	ctx := context.Background()

	meals := []storage.Meal{
		// User 80: current week avg before=4.0, after=8.0
		{UserID: 80, RecordedAt: now.AddDate(0, 0, -1), SatietyBefore: 3, SatietyAfter: 7},
		{UserID: 80, RecordedAt: now.AddDate(0, 0, -3), SatietyBefore: 5, SatietyAfter: 9},
		// User 80: prior week avg before=3.0, after=7.0
		{UserID: 80, RecordedAt: now.AddDate(0, 0, -9), SatietyBefore: 3, SatietyAfter: 7},
		// User 80: earlier in month; 30d avg before=(3+5+3+1)/4=3.0, after=(7+9+7+5)/4=7.0
		{UserID: 80, RecordedAt: now.AddDate(0, 0, -20), SatietyBefore: 1, SatietyAfter: 5},
		// Another user's meals that must not pollute User 80
		{UserID: 81, RecordedAt: now.AddDate(0, 0, -1), SatietyBefore: 10, SatietyAfter: 10},
	}
	for _, m := range meals {
		if _, err := store.SaveMeal(ctx, m); err != nil {
			t.Fatalf("SaveMeal: %v", err)
		}
	}

	// English
	h.HandleUpdate(ctx, sender, msgUpdateLang(80, 80, "en", "/stats"))
	if len(sender.sentRichMessages) == 0 {
		t.Fatal("expected /stats response via SendRichMessage")
	}
	msgEN := sender.sentRichMessages[len(sender.sentRichMessages)-1]
	wantEN := strings.Join([]string{
		"📊 **Satiety stats**",
		"",
		"| Period | Meals | Before (med.) | After (med.) |",
		"| --- | ---: | ---: | ---: |",
		"| Last 7 days | 2 | 4 (4) | 8 (8) |",
		"| Prev. week | 1 | 3 (3) | 7 (7) |",
		"| Last 30 days | 4 | 3 (3) | 7 (7) |",
	}, "\n")
	if msgEN.RichMessage.Markdown != wantEN {
		t.Fatalf("EN /stats mismatch:\ngot:\n%s\n\nwant:\n%s", msgEN.RichMessage.Markdown, wantEN)
	}
	if _, ok := msgEN.ReplyMarkup.(*models.ReplyKeyboardMarkup); !ok {
		t.Fatalf("expected main menu ReplyKeyboardMarkup on /stats response, got %T", msgEN.ReplyMarkup)
	}

	// Russian
	h.HandleUpdate(ctx, sender, msgUpdateLang(80, 80, "ru", "/stats"))
	msgRU := sender.sentRichMessages[len(sender.sentRichMessages)-1]
	wantRU := strings.Join([]string{
		"📊 **Статистика сытости**",
		"",
		"| Период | Приёмов | До еды (мед.) | После еды (мед.) |",
		"| --- | ---: | ---: | ---: |",
		"| За 7 дней | 2 | 4 (4) | 8 (8) |",
		"| Прошлая нед. | 1 | 3 (3) | 7 (7) |",
		"| За 30 дней | 4 | 3 (3) | 7 (7) |",
	}, "\n")
	if msgRU.RichMessage.Markdown != wantRU {
		t.Fatalf("RU /stats mismatch:\ngot:\n%s\n\nwant:\n%s", msgRU.RichMessage.Markdown, wantRU)
	}
}

func TestStatsCommandClearsPendingInput(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, _, sender := newTestHandler(t, now)
	ctx := context.Background()

	// Enter weight-input mode, then send /stats
	h.HandleUpdate(ctx, sender, cbUpdate("st-w1", 82, 82, 821, "weight:start"))
	if !h.isAwaitingWeight(82) {
		t.Fatal("expected user 82 to be awaiting weight")
	}
	h.HandleUpdate(ctx, sender, msgUpdate(82, 82, "/stats"))
	if h.isAwaitingWeight(82) {
		t.Fatal("expected /stats to clear awaiting weight state")
	}

	// Enter custom export range mode, then send /stats
	h.HandleUpdate(ctx, sender, cbUpdate("st-e1", 82, 82, 822, "export:custom"))
	if !h.isAwaitingRange(82) {
		t.Fatal("expected user 82 to be awaiting range")
	}
	h.HandleUpdate(ctx, sender, msgUpdate(82, 82, "/stats"))
	if h.isAwaitingRange(82) {
		t.Fatal("expected /stats to clear awaiting range state")
	}
}

func TestStatsCommandEmptyState(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, _, sender := newTestHandler(t, now)
	ctx := context.Background()

	h.HandleUpdate(ctx, sender, msgUpdateLang(83, 83, "en", "/stats"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != enMessages.statsEmpty {
		t.Fatalf("EN empty /stats = %q, want %q", got, enMessages.statsEmpty)
	}

	h.HandleUpdate(ctx, sender, msgUpdateLang(83, 83, "ru", "/stats"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != ruMessages.statsEmpty {
		t.Fatalf("RU empty /stats = %q, want %q", got, ruMessages.statsEmpty)
	}
}

func TestStatsCommandStoreError(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	_, baseStore, sender := newTestHandler(t, now)
	loc := time.FixedZone("UTC+2", 2*3600)
	h := NewHandler(listMealsErrStore{MealStore: baseStore}, loc, 1)
	h.now = func() time.Time { return now }

	ctx := context.Background()
	h.HandleUpdate(ctx, sender, msgUpdateLang(84, 84, "en", "/stats"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != enMessages.statsDBError {
		t.Fatalf("EN error /stats = %q, want %q", got, enMessages.statsDBError)
	}

	h.HandleUpdate(ctx, sender, msgUpdateLang(84, 84, "ru", "/stats"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != ruMessages.statsDBError {
		t.Fatalf("RU error /stats = %q, want %q", got, ruMessages.statsDBError)
	}
}

func TestWeightReportIncludesSatietyStatsENAndRU(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandlerWithInterval(t, now, 1)
	ctx := context.Background()

	// Seed prior weight and meals for user 85.
	if _, err := store.SaveWeight(ctx, storage.Weight{
		UserID:     85,
		RecordedAt: now.AddDate(0, 0, -7),
		WeightKg:   73.0,
	}); err != nil {
		t.Fatalf("SaveWeight: %v", err)
	}
	for _, m := range []storage.Meal{
		{UserID: 85, RecordedAt: now.AddDate(0, 0, -2), SatietyBefore: 4, SatietyAfter: 8},
		{UserID: 85, RecordedAt: now.AddDate(0, 0, -10), SatietyBefore: 3, SatietyAfter: 7},
	} {
		if _, err := store.SaveMeal(ctx, m); err != nil {
			t.Fatalf("SaveMeal: %v", err)
		}
	}

	// English weigh-in: includes weight confirmation, weight change report, and satiety stats table via Rich Message.
	h.HandleUpdate(ctx, sender, cbUpdateLang("ws-en", 85, 85, "en", 851, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdateLang(85, 85, "en", "72.5"))
	if len(sender.sentRichMessages) == 0 {
		t.Fatal("expected EN weigh-in with satiety stats via SendRichMessage")
	}
	gotEN := sender.sentRichMessages[len(sender.sentRichMessages)-1].RichMessage.Markdown
	for _, want := range []string{
		"✅ Weight recorded (11.12.2026 12:00): 72.5 kg",
		"📈 Weight change:",
		"📊 **Satiety stats**",
		"| Period | Meals | Before (med.) | After (med.) |",
		"| Last 7 days | 1 | 4 (4) | 8 (8) |",
		"| Prev. week | 1 | 3 (3) | 7 (7) |",
		"| Last 30 days | 2 | 3.5 (3.5) | 7.5 (7.5) |",
	} {
		if !strings.Contains(gotEN, want) {
			t.Errorf("EN weigh-in missing %q\nfull message:\n%s", want, gotEN)
		}
	}

	// Russian weigh-in: localized weight and satiety stats table via Rich Message.
	h.HandleUpdate(ctx, sender, cbUpdateLang("ws-ru", 85, 85, "ru", 852, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdateLang(85, 85, "ru", "72,4"))
	gotRU := sender.sentRichMessages[len(sender.sentRichMessages)-1].RichMessage.Markdown
	for _, want := range []string{
		"✅ Вес записан (11.12.2026 12:00): 72.4 кг",
		"📈 Изменение веса:",
		"📊 **Статистика сытости**",
		"| Период | Приёмов | До еды (мед.) | После еды (мед.) |",
		"| За 7 дней | 1 | 4 (4) | 8 (8) |",
		"| Прошлая нед. | 1 | 3 (3) | 7 (7) |",
		"| За 30 дней | 2 | 3.5 (3.5) | 7.5 (7.5) |",
	} {
		if !strings.Contains(gotRU, want) {
			t.Errorf("RU weigh-in missing %q\nfull message:\n%s", want, gotRU)
		}
	}
}

func TestWeightReportFirstWeighInIncludesSatietyStats(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandlerWithInterval(t, now, 1)
	ctx := context.Background()

	if _, err := store.SaveMeal(ctx, storage.Meal{
		UserID:        86,
		RecordedAt:    now.AddDate(0, 0, -1),
		SatietyBefore: 3,
		SatietyAfter:  7,
	}); err != nil {
		t.Fatalf("SaveMeal: %v", err)
	}

	h.HandleUpdate(ctx, sender, cbUpdate("ws-first", 86, 86, 861, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(86, 86, "70.0"))

	if len(sender.sentRichMessages) == 0 {
		t.Fatal("expected first weigh-in with satiety stats via SendRichMessage")
	}
	got := sender.sentRichMessages[len(sender.sentRichMessages)-1].RichMessage.Markdown
	if strings.Contains(got, enMessages.weightReportHeader) {
		t.Errorf("first weigh-in should not include weight change header:\n%s", got)
	}
	for _, want := range []string{
		"✅ Weight recorded (11.12.2026 12:00): 70 kg",
		"📊 **Satiety stats**",
		"| Period | Meals | Before (med.) | After (med.) |",
		"| Last 7 days | 1 | 3 (3) | 7 (7) |",
		"| Last 30 days | 1 | 3 (3) | 7 (7) |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("first weigh-in missing %q\nfull message:\n%s", want, got)
		}
	}
}

func TestWeightReportSatietyListErrorFallback(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	_, baseStore, sender := newTestHandlerWithInterval(t, now, 1)
	loc := time.FixedZone("UTC+2", 2*3600)
	h := NewHandler(listMealsErrStore{MealStore: baseStore}, loc, 1)
	h.now = func() time.Time { return now }

	ctx := context.Background()
	h.HandleUpdate(ctx, sender, cbUpdate("ws-err", 87, 87, 871, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdate(87, 87, "71.5"))

	got := sender.sentMessages[len(sender.sentMessages)-1].Text
	want := enMessages.weightSavedConfirmation("11.12.2026 12:00", "71.5")
	if got != want {
		t.Fatalf("fallback confirmation = %q, want %q", got, want)
	}

	weights, err := baseStore.ListWeights(ctx, 87, nil, nil)
	if err != nil {
		t.Fatalf("ListWeights: %v", err)
	}
	if len(weights) != 1 || weights[0].WeightKg != 71.5 {
		t.Fatalf("expected weight 71.5 to be saved despite meal query error, got %+v", weights)
	}
}

func TestDelayedMealFlowEarlyAnswerSupersedeAndDedup(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	store, err := storage.NewSQLiteStore(filepath.Join(t.TempDir(), "delayed_test.db"))
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	loc := time.FixedZone("UTC+2", 2*3600)
	h := NewHandler(store, loc, config.DefaultWeighInInterval, WithAfterQuestionDelay(25*time.Minute))
	currentTime := now
	h.now = func() time.Time { return currentTime }
	sender := &mockSender{nextMsgID: 100}
	ctx := context.Background()

	// 1. Open meal prompt and verify Backdate button is shown.
	h.HandleUpdate(ctx, sender, msgUpdate(501, 501, enMessages.btnRecordMeal))
	if len(sender.sentMessages) != 1 {
		t.Fatalf("expected 1 sent message, got %d", len(sender.sentMessages))
	}
	kb, ok := sender.sentMessages[0].ReplyMarkup.(*models.InlineKeyboardMarkup)
	if !ok {
		t.Fatalf("expected InlineKeyboardMarkup, got %T", sender.sentMessages[0].ReplyMarkup)
	}
	foundBackdate := false
	for _, row := range kb.InlineKeyboard {
		for _, btn := range row {
			if btn.CallbackData == "meal:backdate:menu" && btn.Text == enMessages.btnBackdate {
				foundBackdate = true
			}
		}
	}
	if !foundBackdate {
		t.Fatalf("expected backdate button in satietyBeforeKeyboard, got %+v", kb.InlineKeyboard)
	}

	// 2. Tap satiety before = 3 -> creates pending meal #1 and edits message to waiting state.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-b1", 501, 501, 101, "meal:before:3"))
	if len(sender.editedMsgs) != 1 {
		t.Fatalf("expected 1 edited message, got %d", len(sender.editedMsgs))
	}
	if !strings.Contains(sender.editedMsgs[0].Text, "25 minutes") {
		t.Fatalf("waiting text = %q, expected 25 minutes", sender.editedMsgs[0].Text)
	}

	// 3. Tap satiety before = 4 -> silently supersedes pending meal #1 and creates #2.
	currentTime = now.Add(2 * time.Minute)
	h.HandleUpdate(ctx, sender, cbUpdate("cb-b2", 501, 501, 102, "meal:before:4"))
	p1, err := store.GetPendingMeal(ctx, 501, 1)
	if err != nil || p1 == nil || p1.Status != storage.PendingStatusSuperseded {
		t.Fatalf("pending #1 = %+v, err=%v; want superseded", p1, err)
	}
	p2, err := store.GetPendingMeal(ctx, 501, 2)
	if err != nil || p2 == nil || p2.Status != storage.PendingStatusPending {
		t.Fatalf("pending #2 = %+v, err=%v; want pending", p2, err)
	}

	// 4. Tap "Already ate, answer now" on #2 -> opens after scale.
	currentTime = now.Add(12 * time.Minute)
	h.HandleUpdate(ctx, sender, cbUpdate("cb-now", 501, 501, 102, "meal:pending:now:2"))
	lastEdit := sender.editedMsgs[len(sender.editedMsgs)-1]
	if !strings.Contains(lastEdit.Text, "How do you feel now?") {
		t.Fatalf("early answer prompt = %q", lastEdit.Text)
	}

	// 5. Complete #2 with satiety after = 8.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-after", 501, 501, 102, "meal:pending:after:2:8"))
	meals, err := store.ListMeals(ctx, 501, nil, nil)
	if err != nil || len(meals) != 1 {
		t.Fatalf("ListMeals = %+v, %v; want 1 meal", meals, err)
	}
	if !meals[0].RecordedAt.Equal(now.Add(2*time.Minute)) || meals[0].FinishedAt == nil || !meals[0].FinishedAt.Equal(now.Add(12*time.Minute)) || meals[0].Backdated {
		t.Fatalf("unexpected completed meal: %+v", meals[0])
	}
	if meals[0].SatietyBefore != 4 || meals[0].SatietyAfter != 8 {
		t.Fatalf("unexpected satiety values: %+v", meals[0])
	}

	// 6. Double-tap #2 -> answers "Already saved", no duplicate meal.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-dup", 501, 501, 102, "meal:pending:after:2:9"))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbAlreadySaved {
		t.Fatalf("double-tap callback = %q, want %q", got, enMessages.cbAlreadySaved)
	}
	meals, _ = store.ListMeals(ctx, 501, nil, nil)
	if len(meals) != 1 {
		t.Fatalf("expected still 1 meal after double-tap, got %d", len(meals))
	}

	// 7. Tap superseded #1 -> answers "Entry expired", no meal inserted.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-old", 501, 501, 101, "meal:pending:after:1:7"))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbMealExpired {
		t.Fatalf("superseded callback = %q, want %q", got, enMessages.cbMealExpired)
	}
}

func TestDelayedMealCancelPreventsReminder(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, now)
	currentTime := now
	h.now = func() time.Time { return currentTime }
	ctx := context.Background()

	h.HandleUpdate(ctx, sender, cbUpdate("cb-b", 502, 502, 201, "meal:before:3"))
	h.HandleUpdate(ctx, sender, cbUpdate("cb-c", 502, 502, 201, "meal:pending:cancel:1"))

	pm, err := store.GetPendingMeal(ctx, 502, 1)
	if err != nil || pm == nil || pm.Status != storage.PendingStatusSuperseded {
		t.Fatalf("cancelled pending meal = %+v, err=%v; want superseded", pm, err)
	}

	// Advance past remind_at: scheduler must not send any reminder.
	currentTime = now.Add(25 * time.Minute)
	h.ProcessPendingMeals(ctx, sender)
	if len(sender.sentMessages) != 0 {
		t.Fatalf("expected 0 reminders for cancelled meal, got %d", len(sender.sentMessages))
	}
}

func TestPendingMealSchedulerReminderAndThreeHourExpiration(t *testing.T) {
	base := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, base)
	currentTime := base
	h.now = func() time.Time { return currentTime }
	ctx := context.Background()

	// Russian user 601 and English user 602 start meals at base.
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-ru", 601, 601, "ru", 301, "meal:before:3"))
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-en", 602, 602, "en", 302, "meal:before:4"))

	// At +19m: nothing due yet.
	currentTime = base.Add(19 * time.Minute)
	h.ProcessPendingMeals(ctx, sender)
	if len(sender.sentMessages) != 0 {
		t.Fatalf("expected 0 reminders at +19m, got %d", len(sender.sentMessages))
	}

	// At +20m: both users receive localized reminders.
	currentTime = base.Add(20 * time.Minute)
	h.ProcessPendingMeals(ctx, sender)
	if len(sender.sentMessages) != 2 {
		t.Fatalf("expected 2 reminders at +20m, got %d", len(sender.sentMessages))
	}
	if !strings.Contains(sender.sentMessages[0].Text, "Как ты сейчас?") {
		t.Fatalf("expected Russian reminder for user 601, got %q", sender.sentMessages[0].Text)
	}
	if !strings.Contains(sender.sentMessages[1].Text, "How do you feel now?") {
		t.Fatalf("expected English reminder for user 602, got %q", sender.sentMessages[1].Text)
	}

	// At +21m: no duplicate reminders.
	currentTime = base.Add(21 * time.Minute)
	h.ProcessPendingMeals(ctx, sender)
	if len(sender.sentMessages) != 2 {
		t.Fatalf("expected no duplicate reminders at +21m, got %d", len(sender.sentMessages))
	}

	// User 601 answers at +25m via reminder.
	currentTime = base.Add(25 * time.Minute)
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-ans-ru", 601, 601, "ru", 11, "meal:pending:after:1:8"))
	meals601, err := store.ListMeals(ctx, 601, nil, nil)
	if err != nil || len(meals601) != 1 {
		t.Fatalf("user 601 meals = %+v, %v; want 1", meals601, err)
	}
	if !meals601[0].RecordedAt.Equal(base) || meals601[0].FinishedAt == nil || !meals601[0].FinishedAt.Equal(base.Add(25*time.Minute)) {
		t.Fatalf("unexpected timestamps for user 601 meal: %+v", meals601[0])
	}

	// User 602 ignores reminder; at +3h scheduler expires user 602's pending meal.
	currentTime = base.Add(3 * time.Hour)
	h.ProcessPendingMeals(ctx, sender)
	pm602, err := store.GetPendingMeal(ctx, 602, 2)
	if err != nil || pm602 == nil || pm602.Status != storage.PendingStatusExpired {
		t.Fatalf("user 602 pending meal at +3h = %+v, err=%v; want expired", pm602, err)
	}

	// User 602 taps leftover reminder message after expiration -> "Entry expired", no meal saved.
	currentTime = base.Add(3*time.Hour + 5*time.Minute)
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-exp-en", 602, 602, "en", 12, "meal:pending:after:2:7"))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbMealExpired {
		t.Fatalf("expired reminder callback = %q, want %q", got, enMessages.cbMealExpired)
	}
	meals602, _ := store.ListMeals(ctx, 602, nil, nil)
	if len(meals602) != 0 {
		t.Fatalf("expected 0 meals for expired user 602, got %d", len(meals602))
	}
}

func TestBackdatedMealFlowPresetAndCustomHHMM(t *testing.T) {
	// 10:00 UTC == 12:00 UTC+2 (bot timezone).
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, now)
	ctx := context.Background()

	// 1. Open backdate menu and choose 1h preset offset -> 11:00 local (09:00 UTC).
	h.HandleUpdate(ctx, sender, cbUpdate("cb-bd-menu", 701, 701, 401, "meal:backdate:menu"))
	h.HandleUpdate(ctx, sender, cbUpdate("cb-bd-60", 701, 701, 401, "meal:backdate:offset:60"))
	wantPresetTS := now.Add(-60 * time.Minute).Unix()
	h.HandleUpdate(ctx, sender, cbUpdate("cb-bd-b", 701, 701, 401, fmt.Sprintf("meal:bd:before:%d:3", wantPresetTS)))
	h.HandleUpdate(ctx, sender, cbUpdate("cb-bd-a", 701, 701, 401, fmt.Sprintf("meal:bd:after:%d:3:7", wantPresetTS)))

	meals, err := store.ListMeals(ctx, 701, nil, nil)
	if err != nil || len(meals) != 1 {
		t.Fatalf("ListMeals after preset backdate = %+v, %v; want 1", meals, err)
	}
	if !meals[0].RecordedAt.Equal(now.Add(-60*time.Minute)) || meals[0].FinishedAt != nil || !meals[0].Backdated {
		t.Fatalf("unexpected preset backdated meal: %+v", meals[0])
	}

	// 2. Custom HH:MM flow in Russian: malformed and future times rejected, valid past time accepted.
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-bd-custom", 702, 702, "ru", 402, "meal:backdate:custom"))
	if !h.isAwaitingBackdateTime(702) {
		t.Fatal("expected user 702 to be awaiting backdate time")
	}

	// Malformed input.
	h.HandleUpdate(ctx, sender, msgUpdateLang(702, 702, "ru", "25:99"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != ruMessages.backdateTimeInvalid {
		t.Fatalf("malformed time reply = %q, want %q", got, ruMessages.backdateTimeInvalid)
	}
	if !h.isAwaitingBackdateTime(702) {
		t.Fatal("expected user 702 to remain awaiting backdate time after malformed input")
	}

	// Future time (local is 12:00, input 13:30).
	h.HandleUpdate(ctx, sender, msgUpdateLang(702, 702, "ru", "13:30"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != ruMessages.backdateTimeFuture {
		t.Fatalf("future time reply = %q, want %q", got, ruMessages.backdateTimeFuture)
	}
	if !h.isAwaitingBackdateTime(702) {
		t.Fatal("expected user 702 to remain awaiting backdate time after future input")
	}

	// Valid past time (09:30 local -> 07:30 UTC).
	h.HandleUpdate(ctx, sender, msgUpdateLang(702, 702, "ru", "09:30"))
	if h.isAwaitingBackdateTime(702) {
		t.Fatal("expected awaitingBackdateTime to be cleared after valid HH:MM")
	}
	wantCustomTime := time.Date(2026, 12, 11, 7, 30, 0, 0, time.UTC)
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-bd-b2", 702, 702, "ru", 403, fmt.Sprintf("meal:bd:before:%d:2", wantCustomTime.Unix())))
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-bd-a2", 702, 702, "ru", 403, fmt.Sprintf("meal:bd:after:%d:2:8", wantCustomTime.Unix())))

	meals702, err := store.ListMeals(ctx, 702, nil, nil)
	if err != nil || len(meals702) != 1 {
		t.Fatalf("ListMeals user 702 = %+v, %v; want 1", meals702, err)
	}
	if !meals702[0].RecordedAt.Equal(wantCustomTime) || meals702[0].FinishedAt != nil || !meals702[0].Backdated {
		t.Fatalf("unexpected custom backdated meal: %+v", meals702[0])
	}
	if !strings.Contains(sender.editedMsgs[len(sender.editedMsgs)-1].Text, "11.12.2026 09:30") {
		t.Fatalf("expected confirmation with 09:30 local time, got %q", sender.editedMsgs[len(sender.editedMsgs)-1].Text)
	}
}

func TestHistoryEmptyPaginationDetailAndStaleCallback(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, now)
	ctx := context.Background()

	// Empty history returns empty-state message with main menu (no inline pagination).
	h.HandleUpdate(ctx, sender, msgUpdate(801, 801, "/history"))
	if len(sender.sentMessages) != 1 || sender.sentMessages[0].Text != enMessages.historyEmpty {
		t.Fatalf("empty history reply = %+v", sender.sentMessages)
	}

	// Seed 7 meals for user 801 (oldest has next target and backdated=true).
	base := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	target := 4
	var ids []int64
	for i := 0; i < 7; i++ {
		m := storage.Meal{
			UserID:        801,
			RecordedAt:    base.Add(time.Duration(i) * time.Hour),
			SatietyBefore: 2 + (i % 3),
			SatietyAfter:  7 + (i % 3),
		}
		if i == 0 {
			m.NextSatietyTarget = &target
			m.Backdated = true
		}
		id, err := store.SaveMeal(ctx, m)
		if err != nil {
			t.Fatalf("SaveMeal %d: %v", i, err)
		}
		ids = append(ids, id)
	}

	// Open via localized History button (cross-locale Russian button with English user).
	h.HandleUpdate(ctx, sender, msgUpdate(801, 801, ruMessages.btnHistory))
	lastSent := sender.sentMessages[len(sender.sentMessages)-1]
	if !strings.Contains(lastSent.Text, "page 1/2") || !strings.Contains(lastSent.Text, "total: 7") {
		t.Fatalf("page 1 header = %q", lastSent.Text)
	}
	kb1, ok := lastSent.ReplyMarkup.(*models.InlineKeyboardMarkup)
	if !ok {
		t.Fatalf("expected inline keyboard, got %T", lastSent.ReplyMarkup)
	}
	// 5 meal rows + 1 nav row (only Next) + 1 cancel row = 7 rows.
	if len(kb1.InlineKeyboard) != 7 {
		t.Fatalf("page 1 row count = %d, want 7", len(kb1.InlineKeyboard))
	}
	if kb1.InlineKeyboard[0][0].CallbackData != fmt.Sprintf("history:view:%d:0", ids[6]) {
		t.Fatalf("newest meal callback = %q, want meal %d", kb1.InlineKeyboard[0][0].CallbackData, ids[6])
	}
	if len(kb1.InlineKeyboard[5]) != 1 || kb1.InlineKeyboard[5][0].CallbackData != "history:list:1" {
		t.Fatalf("page 1 nav row = %+v, want only Next", kb1.InlineKeyboard[5])
	}

	// Navigate to page 2.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-h-p2", 801, 801, 12, "history:list:1"))
	editP2 := sender.editedMsgs[len(sender.editedMsgs)-1]
	if !strings.Contains(editP2.Text, "page 2/2") {
		t.Fatalf("page 2 header = %q", editP2.Text)
	}
	kb2 := editP2.ReplyMarkup.(*models.InlineKeyboardMarkup)
	// 2 meal rows + 1 nav row (only Prev) + 1 cancel row = 4 rows.
	if len(kb2.InlineKeyboard) != 4 {
		t.Fatalf("page 2 row count = %d, want 4", len(kb2.InlineKeyboard))
	}
	if len(kb2.InlineKeyboard[2]) != 1 || kb2.InlineKeyboard[2][0].CallbackData != "history:list:0" {
		t.Fatalf("page 2 nav row = %+v, want only Prev", kb2.InlineKeyboard[2])
	}

	// Open detail view for oldest meal (has next target and backdated=true).
	h.HandleUpdate(ctx, sender, cbUpdate("cb-h-view", 801, 801, 12, fmt.Sprintf("history:view:%d:1", ids[0])))
	detailEdit := sender.editedMsgs[len(sender.editedMsgs)-1]
	for _, want := range []string{"10.12.2026 08:00", "Satiety before: 2/10", "Satiety after: 7/10", "Change: +5", "Next meal target: 4/10", "Backdated: yes"} {
		if !strings.Contains(detailEdit.Text, want) {
			t.Fatalf("detail text missing %q: %q", want, detailEdit.Text)
		}
	}

	// Stale/missing meal callback answers with cbMealNotFound.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-h-stale", 801, 801, 12, "history:view:999999:0"))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbMealNotFound {
		t.Fatalf("stale callback answer = %q, want %q", got, enMessages.cbMealNotFound)
	}

	// Close history menu.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-h-close", 801, 801, 12, "history:close"))
	if got := sender.editedMsgs[len(sender.editedMsgs)-1].Text; got != enMessages.historyClosed {
		t.Fatalf("close history text = %q, want %q", got, enMessages.historyClosed)
	}
}

func TestHistoryEditSatietyAndTime(t *testing.T) {
	// Local time in UTC+2 is 2026-12-11 12:00.
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, now)
	ctx := context.Background()

	// Meal recorded yesterday 2026-12-10 13:00 local (11:00 UTC).
	origTime := time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)
	mealID, err := store.SaveMeal(ctx, storage.Meal{
		UserID:        802,
		RecordedAt:    origTime,
		SatietyBefore: 3,
		SatietyAfter:  7,
	})
	if err != nil {
		t.Fatalf("SaveMeal: %v", err)
	}

	// Open edit-before prompt, then tap Back -> unchanged.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-eb-1", 802, 802, 20, fmt.Sprintf("history:edit:before:%d:0", mealID)))
	if !strings.Contains(sender.editedMsgs[len(sender.editedMsgs)-1].Text, "Current satiety BEFORE: 3/10") {
		t.Fatalf("edit before prompt = %q", sender.editedMsgs[len(sender.editedMsgs)-1].Text)
	}
	h.HandleUpdate(ctx, sender, cbUpdate("cb-eb-back", 802, 802, 20, fmt.Sprintf("history:view:%d:0", mealID)))

	// Update satiety_before to 2 -> delta becomes +5.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-sb", 802, 802, 20, fmt.Sprintf("history:set:before:%d:0:2", mealID)))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbSaved {
		t.Fatalf("set before cb = %q, want %q", got, enMessages.cbSaved)
	}
	if txt := sender.editedMsgs[len(sender.editedMsgs)-1].Text; !strings.Contains(txt, "Satiety before: 2/10") || !strings.Contains(txt, "Change: +5") {
		t.Fatalf("detail after set before = %q", txt)
	}

	// Update satiety_after to 9 -> delta becomes +7.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-ea", 802, 802, 20, fmt.Sprintf("history:edit:after:%d:0", mealID)))
	h.HandleUpdate(ctx, sender, cbUpdate("cb-sa", 802, 802, 20, fmt.Sprintf("history:set:after:%d:0:9", mealID)))
	if txt := sender.editedMsgs[len(sender.editedMsgs)-1].Text; !strings.Contains(txt, "Satiety after: 9/10") || !strings.Contains(txt, "Change: +7") {
		t.Fatalf("detail after set after = %q", txt)
	}

	// Start edit time -> malformed and future rejected, HH:MM preserves meal's 2026-12-10 date.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-et", 802, 802, 20, fmt.Sprintf("history:edit:time:%d:0", mealID)))
	if _, ok := h.getAwaitingEditTime(802); !ok {
		t.Fatal("expected awaitingEditTime to be set")
	}

	h.HandleUpdate(ctx, sender, msgUpdate(802, 802, "not-a-time"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != enMessages.editTimeInvalid {
		t.Fatalf("malformed time reply = %q, want %q", got, enMessages.editTimeInvalid)
	}
	if _, ok := h.getAwaitingEditTime(802); !ok {
		t.Fatal("expected awaitingEditTime to remain set after invalid input")
	}

	h.HandleUpdate(ctx, sender, msgUpdate(802, 802, "11.12.2026 13:00"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != enMessages.editTimeFuture {
		t.Fatalf("future time reply = %q, want %q", got, enMessages.editTimeFuture)
	}

	// Valid HH:MM (14:30) keeps yesterday's date 2026-12-10 -> 12:30 UTC.
	h.HandleUpdate(ctx, sender, msgUpdate(802, 802, "14:30"))
	if _, ok := h.getAwaitingEditTime(802); ok {
		t.Fatal("expected awaitingEditTime to be cleared after valid edit")
	}
	gotMeal, err := store.GetMeal(ctx, 802, mealID)
	if err != nil || gotMeal == nil {
		t.Fatalf("GetMeal after HH:MM edit = %+v, %v", gotMeal, err)
	}
	wantHHMM := time.Date(2026, 12, 10, 12, 30, 0, 0, time.UTC)
	if !gotMeal.RecordedAt.Equal(wantHHMM) || gotMeal.SatietyBefore != 2 || gotMeal.SatietyAfter != 9 {
		t.Fatalf("meal after HH:MM edit = %+v, want RecordedAt=%v before=2 after=9", gotMeal, wantHHMM)
	}
	if txt := sender.sentMessages[len(sender.sentMessages)-1].Text; !strings.Contains(txt, "10.12.2026 14:30") {
		t.Fatalf("updated detail missing 10.12.2026 14:30: %q", txt)
	}

	// Full timestamp YYYY-MM-DD HH:MM updates both date and time.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-et2", 802, 802, 21, fmt.Sprintf("history:edit:time:%d:0", mealID)))
	h.HandleUpdate(ctx, sender, msgUpdate(802, 802, "2026-12-09 19:15"))
	gotMeal2, err := store.GetMeal(ctx, 802, mealID)
	if err != nil || gotMeal2 == nil {
		t.Fatalf("GetMeal after full timestamp edit = %+v, %v", gotMeal2, err)
	}
	wantFull := time.Date(2026, 12, 9, 17, 15, 0, 0, time.UTC)
	if !gotMeal2.RecordedAt.Equal(wantFull) {
		t.Fatalf("RecordedAt = %v, want %v", gotMeal2.RecordedAt, wantFull)
	}

	// /cancel clears awaitingEditTime without modifying the meal.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-et3", 802, 802, 22, fmt.Sprintf("history:edit:time:%d:0", mealID)))
	h.HandleUpdate(ctx, sender, msgUpdate(802, 802, "/cancel"))
	if _, ok := h.getAwaitingEditTime(802); ok {
		t.Fatal("expected /cancel to clear awaitingEditTime")
	}
	gotMeal3, _ := store.GetMeal(ctx, 802, mealID)
	if !gotMeal3.RecordedAt.Equal(wantFull) {
		t.Fatalf("meal changed after /cancel: %+v", gotMeal3)
	}
}

func TestHistoryDeleteConfirmClampingIsolationAndRussian(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, now)
	ctx := context.Background()

	// Seed 6 meals for user 803 (page 0 has 5, page 1 has 1 — oldest meal is ids[0]).
	base := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	var ids []int64
	for i := 0; i < 6; i++ {
		id, err := store.SaveMeal(ctx, storage.Meal{
			UserID:        803,
			RecordedAt:    base.Add(time.Duration(i) * time.Hour),
			SatietyBefore: 3,
			SatietyAfter:  8,
		})
		if err != nil {
			t.Fatalf("SaveMeal %d: %v", i, err)
		}
		ids = append(ids, id)
	}

	// Cross-user delete/edit attempts by user 804 are rejected.
	h.HandleUpdate(ctx, sender, cbUpdate("cb-x-del", 804, 804, 30, fmt.Sprintf("history:delconfirm:%d:0", ids[0])))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbMealNotFound {
		t.Fatalf("cross-user delete answer = %q, want %q", got, enMessages.cbMealNotFound)
	}
	h.HandleUpdate(ctx, sender, cbUpdate("cb-x-set", 804, 804, 30, fmt.Sprintf("history:set:before:%d:0:1", ids[0])))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbMealNotFound {
		t.Fatalf("cross-user edit answer = %q, want %q", got, enMessages.cbMealNotFound)
	}
	stillThere, err := store.GetMeal(ctx, 803, ids[0])
	if err != nil || stillThere == nil || stillThere.SatietyBefore != 3 {
		t.Fatalf("user 803 meal affected by cross-user attempts: %+v, %v", stillThere, err)
	}

	// Tap Delete on oldest meal (page 1) in Russian -> shows confirmation, does not delete yet.
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-ru-del", 803, 803, "ru", 31, fmt.Sprintf("history:del:%d:1", ids[0])))
	if txt := sender.editedMsgs[len(sender.editedMsgs)-1].Text; !strings.Contains(txt, "Удалить эту запись") {
		t.Fatalf("ru delete confirm prompt = %q", txt)
	}
	if m, _ := store.GetMeal(ctx, 803, ids[0]); m == nil {
		t.Fatal("meal must not be deleted before confirmation")
	}

	// Cancel deletion via Back -> returns to detail card in Russian.
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-ru-back", 803, 803, "ru", 31, fmt.Sprintf("history:view:%d:1", ids[0])))
	if txt := sender.editedMsgs[len(sender.editedMsgs)-1].Text; !strings.Contains(txt, "Запись о приёме пищи") {
		t.Fatalf("ru detail after cancel delete = %q", txt)
	}

	// Confirm deletion of the sole meal on page 1 -> clamps back to page 1/1 (5 remaining meals).
	h.HandleUpdate(ctx, sender, cbUpdateLang("cb-ru-delok", 803, 803, "ru", 31, fmt.Sprintf("history:delconfirm:%d:1", ids[0])))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != ruMessages.cbDeleted {
		t.Fatalf("ru deleted cb = %q, want %q", got, ruMessages.cbDeleted)
	}
	if txt := sender.editedMsgs[len(sender.editedMsgs)-1].Text; !strings.Contains(txt, "стр. 1/1") || !strings.Contains(txt, "всего: 5") {
		t.Fatalf("clamped history after delete = %q", txt)
	}
	if m, _ := store.GetMeal(ctx, 803, ids[0]); m != nil {
		t.Fatalf("deleted meal still exists: %+v", m)
	}

	// Delete the single meal of a new user -> shows empty history message.
	onlyID, err := store.SaveMeal(ctx, storage.Meal{
		UserID:        805,
		RecordedAt:    base,
		SatietyBefore: 4,
		SatietyAfter:  7,
	})
	if err != nil {
		t.Fatalf("SaveMeal user 805: %v", err)
	}
	h.HandleUpdate(ctx, sender, cbUpdate("cb-805-del", 805, 805, 32, fmt.Sprintf("history:delconfirm:%d:0", onlyID)))
	if txt := sender.editedMsgs[len(sender.editedMsgs)-1].Text; txt != enMessages.historyEmpty {
		t.Fatalf("after deleting last meal = %q, want %q", txt, enMessages.historyEmpty)
	}
}

func TestSnackLoggingFlowLocalesDedupAndCancel(t *testing.T) {
	fixedNow := time.Date(2026, 12, 11, 10, 30, 0, 0, time.UTC) // 12:30 UTC+2
	h, store, sender := newTestHandler(t, fixedNow)
	ctx := context.Background()

	// Tap EN snack button as EN user -> shows 1-10 scale + backdate + cancel.
	h.HandleUpdate(ctx, sender, msgUpdateLang(901, 901, "en", enMessages.btnRecordSnack))
	if len(sender.sentMessages) != 1 || sender.sentMessages[0].Text != enMessages.snackBeforeText {
		t.Fatalf("EN snack prompt = %+v", sender.sentMessages)
	}
	kb, ok := sender.sentMessages[0].ReplyMarkup.(*models.InlineKeyboardMarkup)
	if !ok || len(kb.InlineKeyboard) != 3 || kb.InlineKeyboard[0][0].CallbackData != "snack:before:1" ||
		kb.InlineKeyboard[2][0].CallbackData != "snack:backdate:menu" ||
		kb.InlineKeyboard[2][1].CallbackData != "snack:cancel" {
		t.Fatalf("unexpected snack inline keyboard: %+v", kb)
	}

	// Select rating 4 -> saves immediately with backdated=false and shows local time + rating.
	h.HandleUpdate(ctx, sender, cbUpdateLang("sn-1", 901, 901, "en", 11, "snack:before:4"))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbSaved {
		t.Fatalf("snack save cb = %q, want %q", got, enMessages.cbSaved)
	}
	lastEdit := sender.editedMsgs[len(sender.editedMsgs)-1]
	if !strings.Contains(lastEdit.Text, "11.12.2026 12:30") || !strings.Contains(lastEdit.Text, "4/10") || lastEdit.ReplyMarkup != nil {
		t.Fatalf("unexpected EN snack confirmation: %+v", lastEdit)
	}

	// Double-tap on same message ID stores only one snack and answers "Already saved".
	h.HandleUpdate(ctx, sender, cbUpdateLang("sn-dup", 901, 901, "en", 11, "snack:before:4"))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbAlreadySaved {
		t.Fatalf("snack double-tap cb = %q, want %q", got, enMessages.cbAlreadySaved)
	}

	snacks, err := store.ListSnacks(ctx, 901, nil, nil)
	if err != nil || len(snacks) != 1 || snacks[0].SatietyBefore != 4 || snacks[0].Backdated || !snacks[0].RecordedAt.Equal(fixedNow) {
		t.Fatalf("saved EN snacks = %+v, err=%v", snacks, err)
	}

	// Cross-locale button (EN label from RU user) and /snack command in RU.
	h.HandleUpdate(ctx, sender, msgUpdateLang(902, 902, "ru", enMessages.btnRecordSnack))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != ruMessages.snackBeforeText {
		t.Fatalf("RU snack prompt from EN button = %q, want %q", got, ruMessages.snackBeforeText)
	}
	h.HandleUpdate(ctx, sender, cbUpdateLang("sn-ru-cancel", 902, 902, "ru", 12, "snack:cancel"))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != ruMessages.cbCancelled {
		t.Fatalf("RU cancel cb = %q", got)
	}
	if got := sender.editedMsgs[len(sender.editedMsgs)-1].Text; got != ruMessages.snackCancelledText {
		t.Fatalf("RU cancel edit = %q", got)
	}

	h.HandleUpdate(ctx, sender, msgUpdateLang(902, 902, "ru", "/snack"))
	h.HandleUpdate(ctx, sender, cbUpdateLang("sn-ru-save", 902, 902, "ru", 13, "snack:before:6"))
	if got := sender.editedMsgs[len(sender.editedMsgs)-1].Text; !strings.Contains(got, "Перекус записан (11.12.2026 12:30)") || !strings.Contains(got, "6/10") {
		t.Fatalf("RU snack confirmation = %q", got)
	}
	snacksRU, err := store.ListSnacks(ctx, 902, nil, nil)
	if err != nil || len(snacksRU) != 1 || snacksRU[0].SatietyBefore != 6 {
		t.Fatalf("saved RU snacks = %+v, err=%v", snacksRU, err)
	}
}

func TestSnackBackdatingPresetsAndCustomTime(t *testing.T) {
	// 12:00 UTC+2
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandler(t, now)
	ctx := context.Background()

	// Preset offset: open backdate menu, choose 1 h, select rating 3.
	h.HandleUpdate(ctx, sender, cbUpdate("sbd-menu", 903, 903, 20, "snack:backdate:menu"))
	h.HandleUpdate(ctx, sender, cbUpdate("sbd-1h", 903, 903, 20, "snack:backdate:offset:60"))
	wantPresetTS := now.Add(-60 * time.Minute).Unix()
	editKB := sender.editedMsgs[len(sender.editedMsgs)-1].ReplyMarkup.(*models.InlineKeyboardMarkup)
	if editKB.InlineKeyboard[0][2].CallbackData != fmt.Sprintf("snack:bd:before:%d:3", wantPresetTS) {
		t.Fatalf("unexpected backdated snack callback: %q", editKB.InlineKeyboard[0][2].CallbackData)
	}
	h.HandleUpdate(ctx, sender, cbUpdate("sbd-save", 903, 903, 20, fmt.Sprintf("snack:bd:before:%d:3", wantPresetTS)))

	// Double-tap on backdated snack message must not create duplicate.
	h.HandleUpdate(ctx, sender, cbUpdate("sbd-dup", 903, 903, 20, fmt.Sprintf("snack:bd:before:%d:3", wantPresetTS)))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbAlreadySaved {
		t.Fatalf("backdated snack double-tap cb = %q, want %q", got, enMessages.cbAlreadySaved)
	}

	// Custom time: malformed and future keep awaiting state; valid HH:MM sends snack scale and saves backdated=true.
	h.HandleUpdate(ctx, sender, cbUpdate("sbd-custom", 903, 903, 21, "snack:backdate:custom"))
	if kind, ok := h.getAwaitingBackdateTime(903); !ok || kind != storage.RecordKindSnack {
		t.Fatalf("awaitingBackdateTime = (%q, %v), want (snack, true)", kind, ok)
	}

	h.HandleUpdate(ctx, sender, msgUpdate(903, 903, "invalid"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != enMessages.backdateTimeInvalid {
		t.Fatalf("invalid time reply = %q", got)
	}
	if !h.isAwaitingBackdateTime(903) {
		t.Fatal("expected awaitingBackdateTime to stay set on invalid input")
	}

	h.HandleUpdate(ctx, sender, msgUpdate(903, 903, "13:00"))
	if got := sender.sentMessages[len(sender.sentMessages)-1].Text; got != enMessages.backdateTimeFuture {
		t.Fatalf("future time reply = %q", got)
	}
	if !h.isAwaitingBackdateTime(903) {
		t.Fatal("expected awaitingBackdateTime to stay set on future time")
	}

	// Valid time 09:45 local (07:45 UTC).
	h.HandleUpdate(ctx, sender, msgUpdate(903, 903, "09:45"))
	if h.isAwaitingBackdateTime(903) {
		t.Fatal("expected awaitingBackdateTime to clear after valid time")
	}
	lastSent := sender.sentMessages[len(sender.sentMessages)-1]
	wantCustomTime := time.Date(2026, 12, 11, 7, 45, 0, 0, time.UTC)
	customKB := lastSent.ReplyMarkup.(*models.InlineKeyboardMarkup)
	if customKB.InlineKeyboard[0][4].CallbackData != fmt.Sprintf("snack:bd:before:%d:5", wantCustomTime.Unix()) {
		t.Fatalf("unexpected custom snack callback: %q", customKB.InlineKeyboard[0][4].CallbackData)
	}
	h.HandleUpdate(ctx, sender, cbUpdate("sbd-custom-save", 903, 903, 22, fmt.Sprintf("snack:bd:before:%d:5", wantCustomTime.Unix())))

	snacks, err := store.ListSnacks(ctx, 903, nil, nil)
	if err != nil || len(snacks) != 2 {
		t.Fatalf("snacks = %+v, err=%v; want 2", snacks, err)
	}
	if !snacks[0].RecordedAt.Equal(wantCustomTime) || snacks[0].SatietyBefore != 5 || !snacks[0].Backdated {
		t.Fatalf("custom backdated snack = %+v", snacks[0])
	}
	if !snacks[1].RecordedAt.Equal(now.Add(-60*time.Minute)) || snacks[1].SatietyBefore != 3 || !snacks[1].Backdated {
		t.Fatalf("preset backdated snack = %+v", snacks[1])
	}
}

func TestSnackDoesNotAffectPendingMealWeighInOrTarget(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandlerWithInterval(t, now, 2)
	ctx := context.Background()

	// Seed 21 meals so user 904 is above nextMealTargetMinRecords (20), and set target=4 on latest meal.
	// Also record a weight right before the 21st meal so user is 1 meal short of weigh-in interval (2).
	base := now.AddDate(0, 0, -10)
	var lastMealID int64
	for i := 0; i < 21; i++ {
		if i == 20 {
			if _, err := store.SaveWeight(ctx, storage.Weight{
				UserID:     904,
				RecordedAt: base.Add(time.Duration(i)*time.Hour - time.Minute),
				WeightKg:   70.0,
			}); err != nil {
				t.Fatalf("SaveWeight: %v", err)
			}
		}
		id, err := store.SaveMeal(ctx, storage.Meal{
			UserID:        904,
			RecordedAt:    base.Add(time.Duration(i) * time.Hour),
			SatietyBefore: 3,
			SatietyAfter:  8,
		})
		if err != nil {
			t.Fatalf("SaveMeal %d: %v", i, err)
		}
		lastMealID = id
	}
	if err := store.SetMealNextTarget(ctx, 904, lastMealID, 4); err != nil {
		t.Fatalf("SetMealNextTarget: %v", err)
	}

	// Start a pending meal.
	h.HandleUpdate(ctx, sender, cbUpdate("pm-start", 904, 904, 30, "meal:before:3"))
	pmBefore, err := store.GetPendingMeal(ctx, 904, 1)
	if err != nil || pmBefore == nil || pmBefore.Status != storage.PendingStatusPending {
		t.Fatalf("pending meal before snack = %+v, err=%v", pmBefore, err)
	}

	sentBefore := len(sender.sentMessages)

	// Log a snack while meal is pending and user is 1 meal short of weigh-in and has a target.
	h.HandleUpdate(ctx, sender, cbUpdate("sn-during", 904, 904, 31, "snack:before:5"))

	// Confirmation must have no weigh-in button, no target comparison, and no follow-up target prompt message.
	snackEdit := sender.editedMsgs[len(sender.editedMsgs)-1]
	if snackEdit.ReplyMarkup != nil {
		t.Fatalf("snack confirmation must not have weigh-in or other markup: %+v", snackEdit.ReplyMarkup)
	}
	if strings.Contains(snackEdit.Text, "Prediction") || strings.Contains(snackEdit.Text, "planned") {
		t.Fatalf("snack confirmation must not include target comparison: %q", snackEdit.Text)
	}
	if len(sender.sentMessages) != sentBefore {
		t.Fatalf("snack must not trigger follow-up target prompt, got %d new messages", len(sender.sentMessages)-sentBefore)
	}

	// Pending meal stays pending with identical RemindAt.
	pmAfter, err := store.GetPendingMeal(ctx, 904, 1)
	if err != nil || pmAfter == nil || pmAfter.Status != storage.PendingStatusPending || !pmAfter.RemindAt.Equal(pmBefore.RemindAt) {
		t.Fatalf("pending meal changed by snack: before=%+v after=%+v", pmBefore, pmAfter)
	}

	// Meal count since last weight is still 1 (unchanged).
	sinceWeight, err := store.CountMealsSinceLastWeight(ctx, 904)
	if err != nil || sinceWeight != 1 {
		t.Fatalf("CountMealsSinceLastWeight = %d, %v; want 1", sinceWeight, err)
	}

	// Completing the pending meal still compares against the previous meal's target (4).
	h.HandleUpdate(ctx, sender, cbUpdate("pm-done", 904, 904, 30, "meal:pending:after:1:8"))
	mealEdit := sender.editedMsgs[len(sender.editedMsgs)-1]
	if !strings.Contains(mealEdit.Text, "planned 4/10, actual 3/10") {
		t.Fatalf("next meal should still compare against target 4: %q", mealEdit.Text)
	}
}

func TestHistorySnackFlowOverlappingIDsStaleAndIsolation(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC) // 12:00 UTC+2
	h, store, sender := newTestHandler(t, now)
	ctx := context.Background()

	// Create 1 meal (ID=1) and 1 snack (ID=1) for user 905 so their IDs overlap!
	mealTime := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	snackTime := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	mealID, err := store.SaveMeal(ctx, storage.Meal{
		UserID:        905,
		RecordedAt:    mealTime,
		SatietyBefore: 3,
		SatietyAfter:  8,
	})
	if err != nil {
		t.Fatalf("SaveMeal: %v", err)
	}
	snackID, err := store.SaveSnack(ctx, storage.Snack{
		UserID:        905,
		RecordedAt:    snackTime,
		SatietyBefore: 4,
		Backdated:     true,
	})
	if err != nil {
		t.Fatalf("SaveSnack: %v", err)
	}
	if mealID != snackID {
		t.Fatalf("expected overlapping IDs: mealID=%d snackID=%d", mealID, snackID)
	}

	// Open /history -> shows snack first with 🍪 and only satiety before, then meal, total=2.
	h.HandleUpdate(ctx, sender, msgUpdate(905, 905, "/history"))
	listMsg := sender.sentMessages[len(sender.sentMessages)-1]
	if !strings.Contains(listMsg.Text, "total: 2") {
		t.Fatalf("history header = %q", listMsg.Text)
	}
	kb := listMsg.ReplyMarkup.(*models.InlineKeyboardMarkup)
	if !strings.HasPrefix(kb.InlineKeyboard[0][0].Text, "🍪 ") ||
		strings.Contains(kb.InlineKeyboard[0][0].Text, "→") ||
		kb.InlineKeyboard[0][0].CallbackData != fmt.Sprintf("history:snack:view:%d:0", snackID) {
		t.Fatalf("unexpected snack history button: %+v", kb.InlineKeyboard[0][0])
	}
	if kb.InlineKeyboard[1][0].CallbackData != fmt.Sprintf("history:view:%d:0", mealID) {
		t.Fatalf("unexpected meal history button: %+v", kb.InlineKeyboard[1][0])
	}

	// Open snack detail -> shows time, satiety before, backdated=yes; no satiety after, delta, or target.
	h.HandleUpdate(ctx, sender, cbUpdate("hs-view", 905, 905, 40, fmt.Sprintf("history:snack:view:%d:0", snackID)))
	detailTxt := sender.editedMsgs[len(sender.editedMsgs)-1].Text
	if !strings.Contains(detailTxt, "10.12.2026 14:00") || !strings.Contains(detailTxt, "Satiety before: 4/10") || !strings.Contains(detailTxt, "Backdated: yes") {
		t.Fatalf("unexpected snack detail: %q", detailTxt)
	}
	if strings.Contains(detailTxt, "Satiety after") || strings.Contains(detailTxt, "Change:") || strings.Contains(detailTxt, "target") {
		t.Fatalf("snack detail must not show after/delta/target: %q", detailTxt)
	}

	// Edit snack satiety before to 6 -> meal with same ID must remain untouched.
	h.HandleUpdate(ctx, sender, cbUpdate("hs-eb", 905, 905, 40, fmt.Sprintf("history:snack:edit:before:%d:0", snackID)))
	h.HandleUpdate(ctx, sender, cbUpdate("hs-sb", 905, 905, 40, fmt.Sprintf("history:snack:set:before:%d:0:6", snackID)))
	if got := sender.editedMsgs[len(sender.editedMsgs)-1].Text; !strings.Contains(got, "Satiety before: 6/10") {
		t.Fatalf("snack detail after edit before = %q", got)
	}

	// Edit snack time via HH:MM (15:15 keeps 10.12.2026 -> 13:15 UTC).
	h.HandleUpdate(ctx, sender, cbUpdate("hs-et", 905, 905, 40, fmt.Sprintf("history:snack:edit:time:%d:0", snackID)))
	h.HandleUpdate(ctx, sender, msgUpdate(905, 905, "15:15"))
	updatedSnack, _ := store.GetSnack(ctx, 905, snackID)
	wantNewTime := time.Date(2026, 12, 10, 13, 15, 0, 0, time.UTC)
	if updatedSnack == nil || !updatedSnack.RecordedAt.Equal(wantNewTime) || updatedSnack.SatietyBefore != 6 {
		t.Fatalf("snack after edits = %+v", updatedSnack)
	}

	// Cross-user and stale snack access return cbSnackNotFound and leave snack intact.
	h.HandleUpdate(ctx, sender, cbUpdate("hs-x-view", 906, 906, 41, fmt.Sprintf("history:snack:view:%d:0", snackID)))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbSnackNotFound {
		t.Fatalf("cross-user snack view cb = %q, want %q", got, enMessages.cbSnackNotFound)
	}
	h.HandleUpdate(ctx, sender, cbUpdate("hs-x-del", 906, 906, 41, fmt.Sprintf("history:snack:delconfirm:%d:0", snackID)))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbSnackNotFound {
		t.Fatalf("cross-user snack delete cb = %q, want %q", got, enMessages.cbSnackNotFound)
	}
	h.HandleUpdate(ctx, sender, cbUpdate("hs-stale", 905, 905, 40, "history:snack:view:9999:0"))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbSnackNotFound {
		t.Fatalf("stale snack view cb = %q, want %q", got, enMessages.cbSnackNotFound)
	}

	// Delete snack with confirmation -> snack removed, meal with same ID remains intact!
	h.HandleUpdate(ctx, sender, cbUpdate("hs-del", 905, 905, 40, fmt.Sprintf("history:snack:del:%d:0", snackID)))
	if got := sender.editedMsgs[len(sender.editedMsgs)-1].Text; !strings.Contains(got, "Delete this snack record") {
		t.Fatalf("snack delete confirm prompt = %q", got)
	}
	h.HandleUpdate(ctx, sender, cbUpdate("hs-delok", 905, 905, 40, fmt.Sprintf("history:snack:delconfirm:%d:0", snackID)))
	if got := sender.callbacks[len(sender.callbacks)-1].Text; got != enMessages.cbDeleted {
		t.Fatalf("snack delete cb = %q, want %q", got, enMessages.cbDeleted)
	}
	if s, _ := store.GetSnack(ctx, 905, snackID); s != nil {
		t.Fatalf("deleted snack still exists: %+v", s)
	}
	mealStill, _ := store.GetMeal(ctx, 905, mealID)
	if mealStill == nil || mealStill.SatietyBefore != 3 || mealStill.SatietyAfter != 8 || !mealStill.RecordedAt.Equal(mealTime) {
		t.Fatalf("meal with overlapping ID was modified by snack operations: %+v", mealStill)
	}
}

func TestStatsWeighInAndCSVExportWithSnacks(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	h, store, sender := newTestHandlerWithInterval(t, now, 1)
	ctx := context.Background()

	// User 907: only snacks (no meals) -> /stats, weigh-in, and CSV export all succeed.
	if _, err := store.SaveSnack(ctx, storage.Snack{
		UserID:        907,
		RecordedAt:    now.AddDate(0, 0, -1),
		SatietyBefore: 4,
	}); err != nil {
		t.Fatalf("SaveSnack 907: %v", err)
	}

	h.HandleUpdate(ctx, sender, msgUpdateLang(907, 907, "en", "/stats"))
	if len(sender.sentRichMessages) != 1 {
		t.Fatalf("expected rich message for snack-only /stats, got %d", len(sender.sentRichMessages))
	}
	statsMD := sender.sentRichMessages[0].RichMessage.Markdown
	if !strings.Contains(statsMD, "| Period | Meals | Snacks | Before (med.) | After (med.) |") ||
		!strings.Contains(statsMD, "| Last 7 days | 0 | 1 | — | — |") {
		t.Fatalf("unexpected snack-only /stats markdown:\n%s", statsMD)
	}

	// Weigh-in report for user 907 includes 5-column satiety table.
	h.HandleUpdate(ctx, sender, cbUpdateLang("w907", 907, 907, "ru", 50, "weight:start"))
	h.HandleUpdate(ctx, sender, msgUpdateLang(907, 907, "ru", "71.5"))
	if len(sender.sentRichMessages) != 2 {
		t.Fatalf("expected rich message for weigh-in with snacks, got %d", len(sender.sentRichMessages))
	}
	weightMD := sender.sentRichMessages[1].RichMessage.Markdown
	if !strings.Contains(weightMD, "| Период | Приёмов | Перекусы | До еды (мед.) | После еды (мед.) |") ||
		!strings.Contains(weightMD, "| За 7 дней | 0 | 1 | — | — |") {
		t.Fatalf("unexpected RU weigh-in stats with snacks:\n%s", weightMD)
	}

	// CSV export for snack-only period sends CSV instead of empty message.
	h.HandleUpdate(ctx, sender, cbUpdate("exp-907", 907, 907, 51, "export:7d"))
	if len(sender.documents) != 1 {
		t.Fatalf("expected CSV document for snack-only export, got %d", len(sender.documents))
	}
	rows, err := csv.NewReader(strings.NewReader(sender.documents[0].content)).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("snack-only CSV rows = %v, err=%v", rows, err)
	}
	if rows[0][9] != "type" || rows[1][9] != "snack" || rows[1][5] != "" || rows[1][6] != "" || rows[1][7] != "" {
		t.Fatalf("unexpected snack-only CSV content: %v", rows)
	}
}

