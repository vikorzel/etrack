package bot

import (
	"fmt"
	"strconv"
	"time"

	"github.com/go-telegram/bot/models"

	"meal-bot/internal/storage"
)

func mainKeyboard(locale Locale) *models.ReplyKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.ReplyKeyboardMarkup{
		Keyboard: [][]models.KeyboardButton{
			{
				{Text: msgs.btnRecordMeal},
				{Text: msgs.btnRecordSnack},
			},
			{
				{Text: msgs.btnHistory},
				{Text: msgs.btnExportCSV},
			},
		},
		ResizeKeyboard: true,
		IsPersistent:   true,
	}
}

func satietyBeforeKeyboard(locale Locale) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("meal:before:%d", n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnBackdate, CallbackData: "meal:backdate:menu"},
		{Text: msgs.btnCancel, CallbackData: "meal:cancel"},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func snackBeforeKeyboard(locale Locale) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("snack:before:%d", n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnBackdate, CallbackData: "snack:backdate:menu"},
		{Text: msgs.btnCancel, CallbackData: "snack:cancel"},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func snackBackdateMenuKeyboard(locale Locale) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnBackdate30m, CallbackData: "snack:backdate:offset:30"},
				{Text: msgs.btnBackdate1h, CallbackData: "snack:backdate:offset:60"},
				{Text: msgs.btnBackdate2h, CallbackData: "snack:backdate:offset:120"},
			},
			{
				{Text: msgs.btnBackdateCustom, CallbackData: "snack:backdate:custom"},
			},
			{
				{Text: msgs.btnBack, CallbackData: "snack:back"},
				{Text: msgs.btnCancel, CallbackData: "snack:cancel"},
			},
		},
	}
}

func snackBackdatedBeforeKeyboard(locale Locale, ts int64) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("snack:bd:before:%d:%d", ts, n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnBack, CallbackData: "snack:backdate:menu"},
		{Text: msgs.btnCancel, CallbackData: "snack:cancel"},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func pendingWaitingKeyboard(locale Locale, pendingID int64) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnAlreadyAte, CallbackData: fmt.Sprintf("meal:pending:now:%d", pendingID)},
			},
			{
				{Text: msgs.btnCancel, CallbackData: fmt.Sprintf("meal:pending:cancel:%d", pendingID)},
			},
		},
	}
}

func pendingAfterKeyboard(locale Locale, pendingID int64) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("meal:pending:after:%d:%d", pendingID, n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnCancel, CallbackData: fmt.Sprintf("meal:pending:cancel:%d", pendingID)},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func backdateMenuKeyboard(locale Locale) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnBackdate30m, CallbackData: "meal:backdate:offset:30"},
				{Text: msgs.btnBackdate1h, CallbackData: "meal:backdate:offset:60"},
				{Text: msgs.btnBackdate2h, CallbackData: "meal:backdate:offset:120"},
			},
			{
				{Text: msgs.btnBackdateCustom, CallbackData: "meal:backdate:custom"},
			},
			{
				{Text: msgs.btnBack, CallbackData: "meal:back"},
				{Text: msgs.btnCancel, CallbackData: "meal:cancel"},
			},
		},
	}
}

func backdatedBeforeKeyboard(locale Locale, ts int64) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("meal:bd:before:%d:%d", ts, n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnBack, CallbackData: "meal:backdate:menu"},
		{Text: msgs.btnCancel, CallbackData: "meal:cancel"},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func backdatedAfterKeyboard(locale Locale, ts int64, before int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("meal:bd:after:%d:%d:%d", ts, before, n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnBack, CallbackData: fmt.Sprintf("meal:bd:back:%d", ts)},
		{Text: msgs.btnCancel, CallbackData: "meal:cancel"},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func satietyAfterKeyboard(locale Locale, before int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("meal:after:%d:%d", before, n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnBack, CallbackData: "meal:back"},
		{Text: msgs.btnCancel, CallbackData: "meal:cancel"},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func nextTargetKeyboard(locale Locale, mealID int64) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("meal:target:%d:%d", mealID, n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnSkip, CallbackData: "meal:target:skip"},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func scaleRows(callbackFor func(int) string) [][]models.InlineKeyboardButton {
	row1 := make([]models.InlineKeyboardButton, 0, 5)
	row2 := make([]models.InlineKeyboardButton, 0, 5)
	for i := 1; i <= 5; i++ {
		row1 = append(row1, models.InlineKeyboardButton{
			Text:         strconv.Itoa(i),
			CallbackData: callbackFor(i),
		})
	}
	for i := 6; i <= 10; i++ {
		row2 = append(row2, models.InlineKeyboardButton{
			Text:         strconv.Itoa(i),
			CallbackData: callbackFor(i),
		})
	}
	return [][]models.InlineKeyboardButton{row1, row2}
}

func weighInPromptKeyboard(locale Locale) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnWeighIn, CallbackData: "weight:start"},
			},
		},
	}
}

func weightCancelKeyboard(locale Locale) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnCancel, CallbackData: "weight:cancel"},
			},
		},
	}
}

func exportPeriodKeyboard(locale Locale) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnExport7d, CallbackData: "export:7d"},
				{Text: msgs.btnExport30d, CallbackData: "export:30d"},
			},
			{
				{Text: msgs.btnExportAll, CallbackData: "export:all"},
				{Text: msgs.btnExportCustom, CallbackData: "export:custom"},
			},
			{
				{Text: msgs.btnCancel, CallbackData: "export:cancel"},
			},
		},
	}
}

func historyListKeyboard(locale Locale, loc *time.Location, entries []storage.HistoryEntry, page, totalPages int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := make([][]models.InlineKeyboardButton, 0, len(entries)+2)
	for _, e := range entries {
		var label, cbData string
		if e.Kind == storage.RecordKindSnack {
			label = fmt.Sprintf("🍪 %s  (%d)", e.RecordedAt.In(loc).Format("02.01 15:04"), e.SatietyBefore)
			cbData = fmt.Sprintf("history:snack:view:%d:%d", e.ID, page)
		} else {
			label = fmt.Sprintf("%s  (%d → %d)", e.RecordedAt.In(loc).Format("02.01 15:04"), e.SatietyBefore, e.SatietyAfter)
			cbData = fmt.Sprintf("history:view:%d:%d", e.ID, page)
		}
		rows = append(rows, []models.InlineKeyboardButton{
			{Text: label, CallbackData: cbData},
		})
	}

	var navRow []models.InlineKeyboardButton
	if page > 0 {
		navRow = append(navRow, models.InlineKeyboardButton{
			Text:         msgs.btnPrevPage,
			CallbackData: fmt.Sprintf("history:list:%d", page-1),
		})
	}
	if page+1 < totalPages {
		navRow = append(navRow, models.InlineKeyboardButton{
			Text:         msgs.btnNextPage,
			CallbackData: fmt.Sprintf("history:list:%d", page+1),
		})
	}
	if len(navRow) > 0 {
		rows = append(rows, navRow)
	}

	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnCancel, CallbackData: "history:close"},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func mealDetailKeyboard(locale Locale, mealID int64, page int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnEditBefore, CallbackData: fmt.Sprintf("history:edit:before:%d:%d", mealID, page)},
				{Text: msgs.btnEditAfter, CallbackData: fmt.Sprintf("history:edit:after:%d:%d", mealID, page)},
			},
			{
				{Text: msgs.btnEditTime, CallbackData: fmt.Sprintf("history:edit:time:%d:%d", mealID, page)},
				{Text: msgs.btnDeleteMeal, CallbackData: fmt.Sprintf("history:del:%d:%d", mealID, page)},
			},
			{
				{Text: msgs.btnBack, CallbackData: fmt.Sprintf("history:list:%d", page)},
			},
		},
	}
}

func snackDetailKeyboard(locale Locale, snackID int64, page int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnEditBefore, CallbackData: fmt.Sprintf("history:snack:edit:before:%d:%d", snackID, page)},
				{Text: msgs.btnEditTime, CallbackData: fmt.Sprintf("history:snack:edit:time:%d:%d", snackID, page)},
			},
			{
				{Text: msgs.btnDeleteMeal, CallbackData: fmt.Sprintf("history:snack:del:%d:%d", snackID, page)},
			},
			{
				{Text: msgs.btnBack, CallbackData: fmt.Sprintf("history:list:%d", page)},
			},
		},
	}
}

func mealEditSatietyKeyboard(locale Locale, field string, mealID int64, page int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("history:set:%s:%d:%d:%d", field, mealID, page, n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnBack, CallbackData: fmt.Sprintf("history:view:%d:%d", mealID, page)},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func snackEditBeforeKeyboard(locale Locale, snackID int64, page int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	rows := scaleRows(func(n int) string {
		return fmt.Sprintf("history:snack:set:before:%d:%d:%d", snackID, page, n)
	})
	rows = append(rows, []models.InlineKeyboardButton{
		{Text: msgs.btnBack, CallbackData: fmt.Sprintf("history:snack:view:%d:%d", snackID, page)},
	})
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func mealDeleteConfirmKeyboard(locale Locale, mealID int64, page int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnConfirmDelete, CallbackData: fmt.Sprintf("history:delconfirm:%d:%d", mealID, page)},
			},
			{
				{Text: msgs.btnBack, CallbackData: fmt.Sprintf("history:view:%d:%d", mealID, page)},
			},
		},
	}
}

func snackDeleteConfirmKeyboard(locale Locale, snackID int64, page int) *models.InlineKeyboardMarkup {
	msgs := messagesFor(locale)
	return &models.InlineKeyboardMarkup{
		InlineKeyboard: [][]models.InlineKeyboardButton{
			{
				{Text: msgs.btnConfirmDelete, CallbackData: fmt.Sprintf("history:snack:delconfirm:%d:%d", snackID, page)},
			},
			{
				{Text: msgs.btnBack, CallbackData: fmt.Sprintf("history:snack:view:%d:%d", snackID, page)},
			},
		},
	}
}
