package bot

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"meal-bot/internal/config"
	"meal-bot/internal/storage"
)

// Sender abstracts the Telegram Bot API calls used by Handler so tests can mock transport.
type Sender interface {
	SendMessage(ctx context.Context, params *tgbot.SendMessageParams) (*models.Message, error)
	SendRichMessage(ctx context.Context, params *tgbot.SendRichMessageParams) (*models.Message, error)
	EditMessageText(ctx context.Context, params *tgbot.EditMessageTextParams) (*models.Message, error)
	AnswerCallbackQuery(ctx context.Context, params *tgbot.AnswerCallbackQueryParams) (bool, error)
	SendDocument(ctx context.Context, params *tgbot.SendDocumentParams) (*models.Message, error)
	DeleteMessage(ctx context.Context, params *tgbot.DeleteMessageParams) (bool, error)
}

// MealStore defines the persistence operations required by Handler.
type MealStore interface {
	SaveMeal(ctx context.Context, meal storage.Meal) (int64, error)
	GetMeal(ctx context.Context, userID, mealID int64) (*storage.Meal, error)
	ListMeals(ctx context.Context, userID int64, from, to *time.Time) ([]storage.Meal, error)
	ListRecentMeals(ctx context.Context, userID int64, limit, offset int) ([]storage.Meal, int, error)
	UpdateMeal(ctx context.Context, meal storage.Meal) error
	DeleteMeal(ctx context.Context, userID, mealID int64) error
	CountMeals(ctx context.Context, userID int64) (int, error)
	LatestMeal(ctx context.Context, userID int64) (*storage.Meal, error)
	SetMealNextTarget(ctx context.Context, userID, mealID int64, target int) error
	CountMealsSinceLastWeight(ctx context.Context, userID int64) (int, error)
	SaveSnack(ctx context.Context, snack storage.Snack) (int64, error)
	GetSnack(ctx context.Context, userID, snackID int64) (*storage.Snack, error)
	ListSnacks(ctx context.Context, userID int64, from, to *time.Time) ([]storage.Snack, error)
	UpdateSnack(ctx context.Context, snack storage.Snack) error
	DeleteSnack(ctx context.Context, userID, snackID int64) error
	ListRecentHistory(ctx context.Context, userID int64, limit, offset int) ([]storage.HistoryEntry, int, error)
	SaveWeight(ctx context.Context, weight storage.Weight) (int64, error)
	ListWeights(ctx context.Context, userID int64, from, to *time.Time) ([]storage.Weight, error)
	CreatePendingMeal(ctx context.Context, pm storage.PendingMeal) (int64, error)
	GetPendingMeal(ctx context.Context, userID, pendingID int64) (*storage.PendingMeal, error)
	CancelPendingMeal(ctx context.Context, userID, pendingID int64) error
	ListDuePendingMeals(ctx context.Context, now time.Time) ([]storage.PendingMeal, error)
	MarkPendingMealReminded(ctx context.Context, pendingID int64, remindedAt time.Time) error
	ExpirePendingMeals(ctx context.Context, cutoff time.Time) (int64, error)
	CompletePendingMeal(ctx context.Context, userID, pendingID int64, satietyAfter int, finishedAt, expiryCutoff time.Time) (mealID int64, startedAt time.Time, satietyBefore int, err error)
}

// HandlerOption configures optional Handler behavior.
type HandlerOption func(*Handler)

// WithAdmin configures passphrase-based temporary admin access on Handler.
func WithAdmin(passphrase string, ttl time.Duration) HandlerOption {
	return func(h *Handler) {
		h.adminPassphrase = strings.TrimSpace(passphrase)
		if ttl > 0 {
			h.adminSessionTTL = ttl
		}
	}
}

// WithVersion sets the build version reported by the admin /version command.
func WithVersion(version string) HandlerOption {
	return func(h *Handler) {
		if v := strings.TrimSpace(version); v != "" {
			h.version = v
		}
	}
}

// WithAfterQuestionDelay sets the delay before sending the post-meal satiety reminder.
func WithAfterQuestionDelay(delay time.Duration) HandlerOption {
	return func(h *Handler) {
		if delay > 0 {
			h.afterQuestionDelay = delay
		}
	}
}

// Handler processes Telegram updates for logging meals, periodic weigh-ins, and exporting CSV reports.
type Handler struct {
	store              MealStore
	loc                *time.Location
	weighInInterval    int
	afterQuestionDelay time.Duration
	version            string
	adminPassphrase    string
	adminSessionTTL    time.Duration
	now                func() time.Time

	mu                   sync.Mutex
	awaitingRange        map[int64]bool
	awaitingWeight       map[int64]bool
	awaitingBackdateTime map[int64]storage.RecordKind
	awaitingEditTime     map[int64]editTimeState
	savedMsgKeys         map[string]time.Time
	adminSessions        map[int64]time.Time
}

// NewHandler creates a Handler backed by store, displaying times in loc, and prompting for weigh-in every weighInInterval meals.
func NewHandler(store MealStore, loc *time.Location, weighInInterval int, opts ...HandlerOption) *Handler {
	if loc == nil {
		loc = time.Local
	}
	if weighInInterval <= 0 {
		weighInInterval = config.DefaultWeighInInterval
	}
	h := &Handler{
		store:                store,
		loc:                  loc,
		weighInInterval:      weighInInterval,
		afterQuestionDelay:   config.DefaultAfterQuestionDelay,
		version:              "dev",
		adminSessionTTL:      config.DefaultAdminSessionTTL,
		now:                  time.Now,
		awaitingRange:        make(map[int64]bool),
		awaitingWeight:       make(map[int64]bool),
		awaitingBackdateTime: make(map[int64]storage.RecordKind),
		awaitingEditTime:     make(map[int64]editTimeState),
		savedMsgKeys:         make(map[string]time.Time),
		adminSessions:        make(map[int64]time.Time),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}
	return h
}

// DefaultHandler returns a go-telegram/bot HandlerFunc adapter.
func (h *Handler) DefaultHandler() tgbot.HandlerFunc {
	return func(ctx context.Context, b *tgbot.Bot, update *models.Update) {
		h.HandleUpdate(ctx, b, update)
	}
}

// HandleUpdate routes incoming Telegram messages and inline callback queries.
func (h *Handler) HandleUpdate(ctx context.Context, s Sender, update *models.Update) {
	if update == nil || s == nil {
		return
	}
	if update.CallbackQuery != nil {
		h.handleCallback(ctx, s, update.CallbackQuery)
		return
	}
	if update.Message != nil && update.Message.From != nil {
		h.handleMessage(ctx, s, update.Message)
	}
}

func (h *Handler) handleMessage(ctx context.Context, s Sender, msg *models.Message) {
	userID := msg.From.ID
	chatID := msg.Chat.ID
	locale := resolveLocale(msg.From.LanguageCode)
	msgs := messagesFor(locale)
	text := strings.TrimSpace(msg.Text)

	if h.matchesAdminPassphrase(text) {
		h.handleAdminPassphrase(ctx, s, msg, locale, msgs)
		return
	}

	cmd := parseCommand(text)

	if h.handleAdminCommand(ctx, s, chatID, userID, locale, msgs, cmd) {
		return
	}

	switch {
	case cmd == "/start" || cmd == "/help":
		h.clearPendingInput(userID)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.welcomeText)
	case cmd == "/cancel":
		h.clearPendingInput(userID)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.actionCancelled)
	case cmd == "/stats":
		h.clearPendingInput(userID)
		h.handleStatsCommand(ctx, s, chatID, userID, locale)
	case isRecordMealButton(text) || cmd == "/meal":
		h.clearPendingInput(userID)
		if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
			ChatID:      chatID,
			Text:        msgs.stepBeforeText,
			ReplyMarkup: satietyBeforeKeyboard(locale),
		}); err != nil {
			log.Printf("send step 1 message: %v", err)
		}
	case isRecordSnackButton(text) || cmd == "/snack":
		h.clearPendingInput(userID)
		if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
			ChatID:      chatID,
			Text:        msgs.snackBeforeText,
			ReplyMarkup: snackBeforeKeyboard(locale),
		}); err != nil {
			log.Printf("send snack prompt: %v", err)
		}
	case isHistoryButton(text) || cmd == "/history":
		h.clearPendingInput(userID)
		h.handleHistoryCommand(ctx, s, chatID, userID, locale)
	case isExportCSVButton(text) || cmd == "/export":
		h.clearPendingInput(userID)
		if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
			ChatID:      chatID,
			Text:        msgs.exportChoosePeriod,
			ReplyMarkup: exportPeriodKeyboard(locale),
		}); err != nil {
			log.Printf("send export menu: %v", err)
		}
	case h.isAwaitingWeight(userID):
		h.handleWeightInput(ctx, s, chatID, userID, locale, text)
	case h.isAwaitingRange(userID):
		h.handleCustomRangeInput(ctx, s, chatID, userID, locale, text)
	default:
		if kind, ok := h.getAwaitingBackdateTime(userID); ok {
			if kind == storage.RecordKindSnack {
				h.handleSnackBackdateTimeInput(ctx, s, chatID, userID, locale, text)
			} else {
				h.handleBackdateTimeInput(ctx, s, chatID, userID, locale, text)
			}
			return
		}
		if st, ok := h.getAwaitingEditTime(userID); ok {
			h.handleEditTimeInput(ctx, s, chatID, userID, locale, text, st)
			return
		}
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.unknownInputHint)
	}
}

type callbackContext struct {
	ctx       context.Context
	sender    Sender
	cb        *models.CallbackQuery
	chatID    int64
	messageID int
	hasMsg    bool
	userID    int64
	locale    Locale
	msgs      localeMessages
}

func newCallbackContext(ctx context.Context, s Sender, cb *models.CallbackQuery) callbackContext {
	chatID, messageID, hasMsg := extractCallbackTarget(cb)
	locale := resolveLocale(cb.From.LanguageCode)
	return callbackContext{
		ctx:       ctx,
		sender:    s,
		cb:        cb,
		chatID:    chatID,
		messageID: messageID,
		hasMsg:    hasMsg,
		userID:    cb.From.ID,
		locale:    locale,
		msgs:      messagesFor(locale),
	}
}

func (c callbackContext) answer(text string, alert bool) {
	if _, err := c.sender.AnswerCallbackQuery(c.ctx, &tgbot.AnswerCallbackQueryParams{
		CallbackQueryID: c.cb.ID,
		Text:            text,
		ShowAlert:       alert,
	}); err != nil {
		log.Printf("answer callback query: %v", err)
	}
}

func (c callbackContext) updateMessage(text string, markup models.ReplyMarkup) {
	if c.hasMsg {
		if _, err := c.sender.EditMessageText(c.ctx, &tgbot.EditMessageTextParams{
			ChatID:      c.chatID,
			MessageID:   c.messageID,
			Text:        text,
			ReplyMarkup: markup,
		}); err != nil {
			log.Printf("edit message %d: %v", c.messageID, err)
		}
		return
	}
	if _, err := c.sender.SendMessage(c.ctx, &tgbot.SendMessageParams{
		ChatID:      c.chatID,
		Text:        text,
		ReplyMarkup: markup,
	}); err != nil {
		log.Printf("send fallback message: %v", err)
	}
}

func (h *Handler) handleCallback(ctx context.Context, s Sender, cb *models.CallbackQuery) {
	cc := newCallbackContext(ctx, s, cb)
	switch {
	case strings.HasPrefix(cb.Data, "meal:"):
		h.handleMealCallback(cc, cb.Data)
	case strings.HasPrefix(cb.Data, "snack:"):
		h.handleSnackCallback(cc, cb.Data)
	case strings.HasPrefix(cb.Data, "history:"):
		h.handleHistoryCallback(cc, cb.Data)
	case strings.HasPrefix(cb.Data, "weight:"):
		h.handleWeightCallback(cc, cb.Data)
	case strings.HasPrefix(cb.Data, "export:"):
		h.handleExportCallback(cc, cb.Data)
	default:
		cc.answer(cc.msgs.cbUnknownAction, false)
	}
}

func (h *Handler) sendText(ctx context.Context, s Sender, chatID int64, text string) {
	if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID: chatID,
		Text:   text,
	}); err != nil {
		log.Printf("send message: %v", err)
	}
}

func (h *Handler) sendTextWithMainMenu(ctx context.Context, s Sender, chatID int64, locale Locale, text string) {
	if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID:      chatID,
		Text:        text,
		ReplyMarkup: mainKeyboard(locale),
	}); err != nil {
		log.Printf("send message with menu: %v", err)
	}
}

func (h *Handler) sendRichMarkdownWithMainMenu(ctx context.Context, s Sender, chatID int64, locale Locale, markdown string) {
	if _, err := s.SendRichMessage(ctx, &tgbot.SendRichMessageParams{
		ChatID:      chatID,
		RichMessage: models.InputRichMessage{Markdown: markdown},
		ReplyMarkup: mainKeyboard(locale),
	}); err != nil {
		log.Printf("send rich message with menu: %v", err)
	}
}

func extractCallbackTarget(cb *models.CallbackQuery) (chatID int64, messageID int, hasMsg bool) {
	if cb.Message.Message != nil {
		return cb.Message.Message.Chat.ID, cb.Message.Message.ID, true
	}
	return cb.From.ID, 0, false
}

func parseCommand(text string) string {
	if !strings.HasPrefix(text, "/") {
		return ""
	}
	firstField := strings.Fields(text)[0]
	if idx := strings.Index(firstField, "@"); idx != -1 {
		firstField = firstField[:idx]
	}
	return strings.ToLower(firstField)
}
