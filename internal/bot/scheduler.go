package bot

import (
	"context"
	"log"
	"time"

	tgbot "github.com/go-telegram/bot"
)

const (
	// pendingMealTickInterval controls how frequently the scheduler checks for expired and due pending meals.
	pendingMealTickInterval = 30 * time.Second

	// pendingMealExpiration is the fixed duration after started_at when an unanswered pending meal expires.
	pendingMealExpiration = 3 * time.Hour
)

// RunPendingMealScheduler periodically expires stale pending meals and dispatches due post-meal reminders
// until ctx is cancelled.
func (h *Handler) RunPendingMealScheduler(ctx context.Context, s Sender) {
	if s == nil {
		return
	}
	h.ProcessPendingMeals(ctx, s)

	ticker := time.NewTicker(pendingMealTickInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.ProcessPendingMeals(ctx, s)
		}
	}
}

// ProcessPendingMeals executes one scheduler pass: expiring pending meals older than 3 hours
// and sending localized post-meal satiety prompts for due pending meals.
func (h *Handler) ProcessPendingMeals(ctx context.Context, s Sender) {
	if s == nil {
		return
	}
	now := h.now().UTC()

	if _, err := h.store.ExpirePendingMeals(ctx, now.Add(-pendingMealExpiration)); err != nil {
		log.Printf("expire pending meals: %v", err)
	}

	due, err := h.store.ListDuePendingMeals(ctx, now)
	if err != nil {
		log.Printf("list due pending meals: %v", err)
		return
	}

	for _, pm := range due {
		locale := resolveLocale(pm.Locale)
		msgs := messagesFor(locale)
		if _, err := s.SendMessage(ctx, &tgbot.SendMessageParams{
			ChatID:      pm.ChatID,
			Text:        msgs.mealReminderText(pm.SatietyBefore),
			ReplyMarkup: pendingAfterKeyboard(locale, pm.ID),
		}); err != nil {
			log.Printf("send pending meal reminder %d for user %d: %v", pm.ID, pm.UserID, err)
			continue
		}
		if err := h.store.MarkPendingMealReminded(ctx, pm.ID, now); err != nil {
			log.Printf("mark pending meal %d reminded: %v", pm.ID, err)
		}
	}
}
