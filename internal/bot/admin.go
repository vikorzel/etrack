package bot

import (
	"context"
	"crypto/subtle"
	"log"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func (h *Handler) matchesAdminPassphrase(text string) bool {
	if h.adminPassphrase == "" || text == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(text), []byte(h.adminPassphrase)) == 1
}

func (h *Handler) handleAdminPassphrase(ctx context.Context, s Sender, msg *models.Message, locale Locale, msgs localeMessages) {
	chatID := msg.Chat.ID
	userID := msg.From.ID

	if _, err := s.DeleteMessage(ctx, &tgbot.DeleteMessageParams{
		ChatID:    chatID,
		MessageID: msg.ID,
	}); err != nil {
		log.Printf("delete admin passphrase message %d: %v", msg.ID, err)
	}

	h.clearPendingInput(userID)
	h.grantAdmin(userID)
	h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.adminAccessGranted(h.adminSessionTTL.String()))
}

func (h *Handler) handleAdminCommand(ctx context.Context, s Sender, chatID, userID int64, locale Locale, msgs localeMessages, cmd string) bool {
	if !h.isAdmin(userID) {
		return false
	}
	switch cmd {
	case "/help":
		h.clearPendingInput(userID)
		h.sendTextWithMainMenu(ctx, s, chatID, locale, msgs.adminHelpText)
		return true
	case "/version":
		h.clearPendingInput(userID)
		h.sendText(ctx, s, chatID, msgs.adminVersion(h.version))
		return true
	default:
		return false
	}
}
