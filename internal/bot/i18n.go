package bot

import (
	"errors"
	"fmt"
	"strings"

	"meal-bot/internal/export"
)

// Locale represents a supported bot UI language.
type Locale string

const (
	LocaleEN Locale = "en"
	LocaleRU Locale = "ru"
)

// resolveLocale normalizes Telegram's From.LanguageCode to a supported Locale,
// defaulting empty or unsupported codes to LocaleEN.
func resolveLocale(languageCode string) Locale {
	normalized := strings.ToLower(strings.TrimSpace(languageCode))
	if normalized == "" {
		return LocaleEN
	}
	if idx := strings.IndexAny(normalized, "-_"); idx != -1 {
		normalized = normalized[:idx]
	}
	if normalized == string(LocaleRU) {
		return LocaleRU
	}
	return LocaleEN
}

type localeMessages struct {
	btnRecordMeal  string
	btnRecordSnack string
	btnHistory     string
	btnExportCSV   string

	btnCancel         string
	btnBack           string
	btnSkip           string
	btnClose          string
	btnPrevPage       string
	btnNextPage       string
	btnEditBefore     string
	btnEditAfter      string
	btnEditTime       string
	btnDeleteMeal     string
	btnConfirmDelete  string
	btnWeighIn        string
	btnBackdate       string
	btnAlreadyAte     string
	btnBackdate30m    string
	btnBackdate1h     string
	btnBackdate2h     string
	btnBackdateCustom string
	btnExport7d       string
	btnExport30d      string
	btnExportAll      string
	btnExportCustom   string

	welcomeText        string
	actionCancelled    string
	exportChoosePeriod string
	unknownInputHint   string

	stepBeforeText         string
	stepAfterText          func(before int) string
	mealWaitingText        func(before, delayMinutes int) string
	mealReminderText       func(before int) string
	backdateChooseTime     string
	backdateCustomPrompt   string
	backdateTimeInvalid    string
	backdateTimeFuture     string
	backdateStepBeforeText func(localTime string) string
	backdateStepAfterText  func(localTime string, before int) string
	mealSavedConfirmation  func(localTime string, before, after int, delta string) string
	mealCancelledText      string

	snackBeforeText         string
	snackBackdateChooseTime string
	snackBackdateCustomPrompt string
	snackBackdateBeforeText func(localTime string) string
	snackSavedConfirmation  func(localTime string, before int) string
	snackCancelledText      string

	nextTargetPrompt     string
	nextTargetSaved      func(target int) string
	nextTargetSkipped    string
	nextTargetComparison func(predicted, actual int) string

	weightPrompt            string
	weightInvalid           string
	weightSavedConfirmation func(localTime string, weight string) string
	weightSaveError         string
	weightCancelledText     string
	weightReportHeader      string
	weightPeriodPrevious    string
	weightPeriod1Week       string
	weightPeriod1Month      string
	weightPeriod3Months     string
	weightPeriodAllTime     string
	weightReportLine        func(label, date, delta, baseline string) string

	statsHeader           string
	statsColPeriod        string
	statsColMeals         string
	statsColSnacks        string
	statsColBefore        string
	statsColAfter         string
	statsPeriod7d         string
	statsPeriodPrevWeek   string
	statsPeriod30d        string
	statsNoRecentWeekNote string
	statsEmpty            string
	statsDBError          string

	cbInvalidValue  string
	cbInvalidData   string
	cbAlreadySaved  string
	cbMealExpired   string
	cbMealNotFound  string
	cbSnackNotFound string
	cbSaveError     string
	cbSaved         string
	cbDeleted       string
	cbCancelled     string
	cbSkipped       string
	cbUnknownAction string

	historyHeader          func(page, totalPages, total int) string
	historyEmpty           string
	historyClosed          string
	historyDBError         string
	mealDetailText         func(localTime string, before, after int, delta string, nextTarget *int, backdated bool) string
	snackDetailText        func(localTime string, before int, backdated bool) string
	editBeforePrompt       func(localTime string, current int) string
	editAfterPrompt        func(localTime string, current int) string
	snackEditBeforePrompt  func(localTime string, current int) string
	editTimePrompt         func(localTime string) string
	snackEditTimePrompt    func(localTime string) string
	editTimeInvalid        string
	editTimeFuture         string
	editTimeSaved          string
	snackEditTimeSaved     string
	deleteConfirmText      func(localTime string, before, after int) string
	snackDeleteConfirmText func(localTime string, before int) string

	export7dLabel       func(from, to string) string
	export30dLabel      func(from, to string) string
	exportAllLabel      string
	exportAllStatus     string
	exportPeriodStatus  func(label string) string
	exportCustomPrompt  string
	exportRangeInvalid  func(reason string) string
	exportCancelledText string
	exportDBError       string
	exportEmptyRange    func(period string) string
	exportBuildError    string
	exportCaption       func(period string, count int) string
	exportSendError     string

	errEmptyRange         string
	errInvalidRangeFormat string
	errInvalidStartDate   func(token string) string
	errInvalidEndDate     func(token string) string
	errEndBeforeStart     string

	adminAccessGranted func(ttl string) string
	adminHelpText      string
	adminVersion       func(version string) string
}

var enMessages = localeMessages{
	btnRecordMeal:  "🍽 Record meal",
	btnRecordSnack: "🍪 Snack",
	btnHistory:     "📝 History",
	btnExportCSV:   "📊 Export CSV",

	btnCancel:         "❌ Cancel",
	btnBack:           "⬅️ Back",
	btnSkip:           "⏭ Skip",
	btnClose:          "❌ Close",
	btnPrevPage:       "⬅️ Prev",
	btnNextPage:       "Next ➡️",
	btnEditBefore:     "✏️ Before",
	btnEditAfter:      "✏️ After",
	btnEditTime:       "🕒 Time",
	btnDeleteMeal:     "🗑 Delete",
	btnConfirmDelete:  "✅ Confirm delete",
	btnWeighIn:        "⚖️ Weigh in",
	btnBackdate:       "🕘 Backdate",
	btnAlreadyAte:     "✅ Already ate, answer now",
	btnBackdate30m:    "30 min",
	btnBackdate1h:     "1 h",
	btnBackdate2h:     "2 h",
	btnBackdateCustom: "⌨️ Enter time",
	btnExport7d:       "Last 7 days",
	btnExport30d:      "Last 30 days",
	btnExportAll:      "All time",
	btnExportCustom:   "📅 Custom range",

	welcomeText: "Hi! I can help you track your satiety before and after meals.\n\n" +
		"• «🍽 Record meal» — answer 2 questions (1–10 scale)\n" +
		"• «🍪 Snack» (/snack) — quick snack entry (1 rating before)\n" +
		"• «📝 History» — view, edit, or delete saved records\n" +
		"• «📊 Export CSV» — export data to CSV for a selected period",
	actionCancelled:    "Action cancelled.",
	exportChoosePeriod: "Choose a period for CSV export:",
	unknownInputHint: "Use the buttons below:\n" +
		"• «🍽 Record meal» — log a meal\n" +
		"• «🍪 Snack» — log a snack\n" +
		"• «📝 History» — view, edit, or delete records\n" +
		"• «📊 Export CSV» — download CSV",

	stepBeforeText: "Step 1/2. Rate your satiety BEFORE the meal (1 — very hungry, 10 — overstuffed):",
	stepAfterText: func(before int) string {
		return fmt.Sprintf("Satiety before: %d/10\n\nStep 2/2. Rate your satiety AFTER the meal (1 — very hungry, 10 — overstuffed):", before)
	},
	mealWaitingText: func(before, delayMinutes int) string {
		return fmt.Sprintf("Satiety before: %d/10\n\nBon appétit! I'll ask you in %d minutes.", before, delayMinutes)
	},
	mealReminderText: func(before int) string {
		return fmt.Sprintf("How do you feel now? Rate your satiety AFTER the meal (before: %d/10; 1 — very hungry, 10 — overstuffed):", before)
	},
	backdateChooseTime: "When did you eat? Choose an offset or enter a time:",
	backdateCustomPrompt: "Enter the meal time for today in HH:MM format (e.g. 13:30).\n\n" +
		"Send /cancel to cancel.",
	backdateTimeInvalid: "Could not parse time. Enter today's time in 24-hour HH:MM format (e.g. 09:15 or 18:40).\n\n" +
		"Send /cancel to cancel.",
	backdateTimeFuture: "That time is in the future. Please enter a time earlier than now (HH:MM).\n\n" +
		"Send /cancel to cancel.",
	backdateStepBeforeText: func(localTime string) string {
		return fmt.Sprintf("Backdated meal (%s).\nStep 1/2. Rate your satiety BEFORE the meal (1 — very hungry, 10 — overstuffed):", localTime)
	},
	backdateStepAfterText: func(localTime string, before int) string {
		return fmt.Sprintf("Backdated meal (%s).\nSatiety before: %d/10\n\nStep 2/2. Rate your satiety AFTER the meal (1 — very hungry, 10 — overstuffed):", localTime, before)
	},
	mealSavedConfirmation: func(localTime string, before, after int, delta string) string {
		return fmt.Sprintf(
			"✅ Meal recorded (%s)\nSatiety before: %d/10\nSatiety after: %d/10\nChange: %s",
			localTime, before, after, delta,
		)
	},
	mealCancelledText: "Recording cancelled.",

	snackBeforeText:         "🍪 Rate your satiety BEFORE the snack (1 — very hungry, 10 — overstuffed):",
	snackBackdateChooseTime: "When was the snack? Choose an offset or enter a time:",
	snackBackdateCustomPrompt: "Enter the snack time for today in HH:MM format (e.g. 15:30).\n\n" +
		"Send /cancel to cancel.",
	snackBackdateBeforeText: func(localTime string) string {
		return fmt.Sprintf("Backdated snack (%s).\nRate your satiety BEFORE the snack (1 — very hungry, 10 — overstuffed):", localTime)
	},
	snackSavedConfirmation: func(localTime string, before int) string {
		return fmt.Sprintf("🍪 Snack recorded (%s)\nSatiety before: %d/10", localTime, before)
	},
	snackCancelledText: "Recording cancelled.",

	nextTargetPrompt: "At what satiety level do you want to eat next time? (1 — very hungry, 10 — overstuffed):",
	nextTargetSaved: func(target int) string {
		return fmt.Sprintf("🎯 Next meal target saved: %d/10", target)
	},
	nextTargetSkipped: "Next meal target skipped.",
	nextTargetComparison: func(predicted, actual int) string {
		diff := actual - predicted
		switch {
		case diff == 0:
			return fmt.Sprintf("🎯 Prediction vs actual: planned %d/10, actual %d/10 (exact match!)", predicted, actual)
		case diff < 0:
			return fmt.Sprintf("🎯 Prediction vs actual: planned %d/10, actual %d/10 (%s — hungrier than planned)", predicted, actual, formatSignedDelta(diff))
		default:
			return fmt.Sprintf("🎯 Prediction vs actual: planned %d/10, actual %d/10 (%s — less hungry than planned)", predicted, actual, formatSignedDelta(diff))
		}
	},

	weightPrompt: "Enter your current weight in kg (e.g., 72.5).\n\n" +
		"Send /cancel to cancel.",
	weightInvalid: "Could not parse weight. Enter a number in kg greater than 0 and up to 500 (e.g., 72.5 or 72,5).\n\n" +
		"Send /cancel to cancel.",
	weightSavedConfirmation: func(localTime string, weight string) string {
		return fmt.Sprintf("✅ Weight recorded (%s): %s kg", localTime, weight)
	},
	weightSaveError:      "Failed to save weight to the database.",
	weightCancelledText:  "Weigh-in cancelled.",
	weightReportHeader:   "📈 Weight change:",
	weightPeriodPrevious: "Previous",
	weightPeriod1Week:    "1 week",
	weightPeriod1Month:   "1 month",
	weightPeriod3Months:  "3 months",
	weightPeriodAllTime:  "All time",
	weightReportLine: func(label, date, delta, baseline string) string {
		return fmt.Sprintf("• %s (%s): %s kg (from %s kg)", label, date, delta, baseline)
	},

	statsHeader:           "📊 **Satiety stats**",
	statsColPeriod:        "Period",
	statsColMeals:         "Meals",
	statsColSnacks:        "Snacks",
	statsColBefore:        "Before (med.)",
	statsColAfter:         "After (med.)",
	statsPeriod7d:         "Last 7 days",
	statsPeriodPrevWeek:   "Prev. week",
	statsPeriod30d:        "Last 30 days",
	statsNoRecentWeekNote: "No records found in the last 7 days.",
	statsEmpty:            "No records found for the last 30 days.",
	statsDBError:          "Failed to fetch meal statistics from the database.",

	cbInvalidValue:  "Invalid value",
	cbInvalidData:   "Invalid data",
	cbAlreadySaved:  "Already saved",
	cbMealExpired:   "Entry expired",
	cbMealNotFound:  "Meal not found",
	cbSnackNotFound: "Snack not found",
	cbSaveError:     "Failed to save",
	cbSaved:         "Saved!",
	cbDeleted:       "Deleted",
	cbCancelled:     "Cancelled",
	cbSkipped:       "Skipped",
	cbUnknownAction: "Unknown action",

	historyHeader: func(page, totalPages, total int) string {
		return fmt.Sprintf("📝 History (page %d/%d, total: %d)\nSelect a record to edit or delete:", page, totalPages, total)
	},
	historyEmpty:   "No records found yet.",
	historyClosed:  "History closed.",
	historyDBError: "Failed to load meal records from the database.",
	mealDetailText: func(localTime string, before, after int, delta string, nextTarget *int, backdated bool) string {
		var b strings.Builder
		fmt.Fprintf(&b, "🍽 Meal record (%s)\nSatiety before: %d/10\nSatiety after: %d/10\nChange: %s", localTime, before, after, delta)
		if nextTarget != nil {
			fmt.Fprintf(&b, "\nNext meal target: %d/10", *nextTarget)
		}
		if backdated {
			b.WriteString("\nBackdated: yes")
		}
		return b.String()
	},
	snackDetailText: func(localTime string, before int, backdated bool) string {
		var b strings.Builder
		fmt.Fprintf(&b, "🍪 Snack record (%s)\nSatiety before: %d/10", localTime, before)
		if backdated {
			b.WriteString("\nBackdated: yes")
		}
		return b.String()
	},
	editBeforePrompt: func(localTime string, current int) string {
		return fmt.Sprintf("Meal (%s)\nCurrent satiety BEFORE: %d/10\n\nChoose a new rating (1–10):", localTime, current)
	},
	editAfterPrompt: func(localTime string, current int) string {
		return fmt.Sprintf("Meal (%s)\nCurrent satiety AFTER: %d/10\n\nChoose a new rating (1–10):", localTime, current)
	},
	snackEditBeforePrompt: func(localTime string, current int) string {
		return fmt.Sprintf("Snack (%s)\nCurrent satiety BEFORE: %d/10\n\nChoose a new rating (1–10):", localTime, current)
	},
	editTimePrompt: func(localTime string) string {
		return fmt.Sprintf(
			"Editing meal time (current: %s).\nEnter a new time as HH:MM (keeps the same date), DD.MM.YYYY HH:MM, or YYYY-MM-DD HH:MM.\n\nSend /cancel to cancel.",
			localTime,
		)
	},
	snackEditTimePrompt: func(localTime string) string {
		return fmt.Sprintf(
			"Editing snack time (current: %s).\nEnter a new time as HH:MM (keeps the same date), DD.MM.YYYY HH:MM, or YYYY-MM-DD HH:MM.\n\nSend /cancel to cancel.",
			localTime,
		)
	},
	editTimeInvalid: "Could not parse date/time. Use HH:MM, DD.MM.YYYY HH:MM, or YYYY-MM-DD HH:MM (e.g. 13:30 or 10.12.2026 13:30).\n\n" +
		"Send /cancel to cancel.",
	editTimeFuture: "That time is in the future. Please enter a time earlier than now.\n\n" +
		"Send /cancel to cancel.",
	editTimeSaved:      "✅ Meal time updated.",
	snackEditTimeSaved: "✅ Snack time updated.",
	deleteConfirmText: func(localTime string, before, after int) string {
		return fmt.Sprintf("🗑 Delete this meal record?\n\n%s — %d → %d\n\nThis action cannot be undone.", localTime, before, after)
	},
	snackDeleteConfirmText: func(localTime string, before int) string {
		return fmt.Sprintf("🗑 Delete this snack record?\n\n🍪 %s — %d/10\n\nThis action cannot be undone.", localTime, before)
	},

	export7dLabel: func(from, to string) string {
		return fmt.Sprintf("%s — %s (7 days)", from, to)
	},
	export30dLabel: func(from, to string) string {
		return fmt.Sprintf("%s — %s (30 days)", from, to)
	},
	exportAllLabel:  "all time",
	exportAllStatus: "Exporting all time",
	exportPeriodStatus: func(label string) string {
		return "Exporting period: " + label
	},
	exportCustomPrompt: "Enter a date or date range.\n\n" +
		"Examples:\n" +
		"• 01.11.2026 - 24.11.2026\n" +
		"• 2026-11-01 - 2026-11-24\n" +
		"• 24.11.2026\n\n" +
		"Send /cancel to cancel",
	exportRangeInvalid: func(reason string) string {
		return fmt.Sprintf(
			"Could not parse period: %s.\n\n"+
				"Format examples:\n"+
				"• 01.11.2026 - 24.11.2026\n"+
				"• 2026-11-01 - 2026-11-24\n"+
				"• 24.11.2026\n\n"+
				"Send /cancel to cancel",
			reason,
		)
	},
	exportCancelledText: "Export cancelled.",
	exportDBError:       "Failed to fetch records from the database.",
	exportEmptyRange: func(period string) string {
		return fmt.Sprintf("No records found for period «%s».", period)
	},
	exportBuildError: "Failed to generate CSV file.",
	exportCaption: func(period string, count int) string {
		return fmt.Sprintf("CSV for period: %s\nRecords: %d", period, count)
	},
	exportSendError: "Failed to send CSV file.",

	errEmptyRange:         "empty period",
	errInvalidRangeFormat: "invalid date or range format",
	errInvalidStartDate: func(token string) string {
		return fmt.Sprintf("invalid start date %q", token)
	},
	errInvalidEndDate: func(token string) string {
		return fmt.Sprintf("invalid end date %q", token)
	},
	errEndBeforeStart: "end date is before start date",

	adminAccessGranted: func(ttl string) string {
		return fmt.Sprintf("🔐 Admin access granted for %s.\nSend /help to see available admin commands.", ttl)
	},
	adminHelpText: "🛠 Admin commands:\n" +
		"• /help — show available admin commands\n" +
		"• /version — show bot version",
	adminVersion: func(version string) string {
		return fmt.Sprintf("Bot version: %s", version)
	},
}

var ruMessages = localeMessages{
	btnRecordMeal:  "🍽 Записать приём пищи",
	btnRecordSnack: "🍪 Перекус",
	btnHistory:     "📝 История",
	btnExportCSV:   "📊 Выгрузить CSV",

	btnCancel:         "❌ Отмена",
	btnBack:           "⬅️ Назад",
	btnSkip:           "⏭ Пропустить",
	btnClose:          "❌ Закрыть",
	btnPrevPage:       "⬅️ Назад",
	btnNextPage:       "Вперёд ➡️",
	btnEditBefore:     "✏️ До еды",
	btnEditAfter:      "✏️ После еды",
	btnEditTime:       "🕒 Время",
	btnDeleteMeal:     "🗑 Удалить",
	btnConfirmDelete:  "✅ Да, удалить",
	btnWeighIn:        "⚖️ Взвеситься",
	btnBackdate:       "🕘 Задним числом",
	btnAlreadyAte:     "✅ Уже поел, ответить",
	btnBackdate30m:    "30 мин",
	btnBackdate1h:     "1 ч",
	btnBackdate2h:     "2 ч",
	btnBackdateCustom: "⌨️ Ввести время",
	btnExport7d:       "За 7 дней",
	btnExport30d:      "За 30 дней",
	btnExportAll:      "За всё время",
	btnExportCustom:   "📅 Свой период",

	welcomeText: "Привет! Я помогу отслеживать сытость до и после приёма пищи.\n\n" +
		"• «🍽 Записать приём пищи» — ответить на 2 вопроса (шкала 1–10)\n" +
		"• «🍪 Перекус» (/snack) — быстрая запись перекуса (1 оценка до)\n" +
		"• «📝 История» — просмотр, редактирование и удаление записей\n" +
		"• «📊 Выгрузить CSV» — выгрузить данные в CSV за выбранный период",
	actionCancelled:    "Действие отменено.",
	exportChoosePeriod: "Выберите период для выгрузки данных в CSV:",
	unknownInputHint: "Используйте кнопки ниже:\n" +
		"• «🍽 Записать приём пищи» — записать приём пищи\n" +
		"• «🍪 Перекус» — записать перекус\n" +
		"• «📝 История» — редактировать или удалить записи\n" +
		"• «📊 Выгрузить CSV» — скачать CSV",

	stepBeforeText: "Шаг 1/2. Оцените сытость ДО приёма пищи (1 — очень голоден, 10 — переел):",
	stepAfterText: func(before int) string {
		return fmt.Sprintf("Сытость до: %d/10\n\nШаг 2/2. Оцените сытость ПОСЛЕ приёма пищи (1 — очень голоден, 10 — переел):", before)
	},
	mealWaitingText: func(before, delayMinutes int) string {
		return fmt.Sprintf("Сытость до: %d/10\n\nПриятного аппетита, спрошу через %d минут.", before, delayMinutes)
	},
	mealReminderText: func(before int) string {
		return fmt.Sprintf("Как ты сейчас? Оцените сытость ПОСЛЕ приёма пищи (до: %d/10; 1 — очень голоден, 10 — переел):", before)
	},
	backdateChooseTime: "Когда вы ели? Выберите вариант или введите время:",
	backdateCustomPrompt: "Введите время приёма пищи за сегодня в формате ЧЧ:ММ (например, 13:30).\n\n" +
		"Для отмены введите /cancel.",
	backdateTimeInvalid: "Не удалось распознать время. Введите время за сегодня в формате ЧЧ:ММ (например, 09:15 или 18:40).\n\n" +
		"Для отмены введите /cancel.",
	backdateTimeFuture: "Это время из будущего. Введите время не позже текущего (ЧЧ:ММ).\n\n" +
		"Для отмены введите /cancel.",
	backdateStepBeforeText: func(localTime string) string {
		return fmt.Sprintf("Запись задним числом (%s).\nШаг 1/2. Оцените сытость ДО приёма пищи (1 — очень голоден, 10 — переел):", localTime)
	},
	backdateStepAfterText: func(localTime string, before int) string {
		return fmt.Sprintf("Запись задним числом (%s).\nСытость до: %d/10\n\nШаг 2/2. Оцените сытость ПОСЛЕ приёма пищи (1 — очень голоден, 10 — переел):", localTime, before)
	},
	mealSavedConfirmation: func(localTime string, before, after int, delta string) string {
		return fmt.Sprintf(
			"✅ Приём пищи записан (%s)\nСытость до: %d/10\nСытость после: %d/10\nИзменение: %s",
			localTime, before, after, delta,
		)
	},
	mealCancelledText: "Запись отменена.",

	snackBeforeText:         "🍪 Оцените сытость ДО перекуса (1 — очень голоден, 10 — переел):",
	snackBackdateChooseTime: "Когда был перекус? Выберите вариант или введите время:",
	snackBackdateCustomPrompt: "Введите время перекуса за сегодня в формате ЧЧ:ММ (например, 15:30).\n\n" +
		"Для отмены введите /cancel.",
	snackBackdateBeforeText: func(localTime string) string {
		return fmt.Sprintf("Перекус задним числом (%s).\nОцените сытость ДО перекуса (1 — очень голоден, 10 — переел):", localTime)
	},
	snackSavedConfirmation: func(localTime string, before int) string {
		return fmt.Sprintf("🍪 Перекус записан (%s)\nСытость до: %d/10", localTime, before)
	},
	snackCancelledText: "Запись отменена.",

	nextTargetPrompt: "На каком уровне сытости вы хотите поесть в следующий раз? (1 — очень голоден, 10 — переел):",
	nextTargetSaved: func(target int) string {
		return fmt.Sprintf("🎯 Цель на следующий приём пищи сохранена: %d/10", target)
	},
	nextTargetSkipped: "Выбор цели на следующий приём пищи пропущен.",
	nextTargetComparison: func(predicted, actual int) string {
		diff := actual - predicted
		switch {
		case diff == 0:
			return fmt.Sprintf("🎯 План и факт: планировали %d/10, фактически %d/10 (точное попадание!)", predicted, actual)
		case diff < 0:
			return fmt.Sprintf("🎯 План и факт: планировали %d/10, фактически %d/10 (%s — голоднее, чем планировали)", predicted, actual, formatSignedDelta(diff))
		default:
			return fmt.Sprintf("🎯 План и факт: планировали %d/10, фактически %d/10 (%s — менее голодны, чем планировали)", predicted, actual, formatSignedDelta(diff))
		}
	},

	weightPrompt: "Введите ваш текущий вес в кг (например, 72.5).\n\n" +
		"Для отмены введите /cancel.",
	weightInvalid: "Не удалось распознать вес. Введите число в кг больше 0 и не больше 500 (например, 72.5 или 72,5).\n\n" +
		"Для отмены введите /cancel.",
	weightSavedConfirmation: func(localTime string, weight string) string {
		return fmt.Sprintf("✅ Вес записан (%s): %s кг", localTime, weight)
	},
	weightSaveError:      "Не удалось сохранить вес в базу данных.",
	weightCancelledText:  "Взвешивание отменено.",
	weightReportHeader:   "📈 Изменение веса:",
	weightPeriodPrevious: "С прошлого",
	weightPeriod1Week:    "За неделю",
	weightPeriod1Month:   "За месяц",
	weightPeriod3Months:  "За 3 месяца",
	weightPeriodAllTime:  "За всё время",
	weightReportLine: func(label, date, delta, baseline string) string {
		return fmt.Sprintf("• %s (%s): %s кг (было %s кг)", label, date, delta, baseline)
	},

	statsHeader:           "📊 **Статистика сытости**",
	statsColPeriod:        "Период",
	statsColMeals:         "Приёмов",
	statsColSnacks:        "Перекусы",
	statsColBefore:        "До еды (мед.)",
	statsColAfter:         "После еды (мед.)",
	statsPeriod7d:         "За 7 дней",
	statsPeriodPrevWeek:   "Прошлая нед.",
	statsPeriod30d:        "За 30 дней",
	statsNoRecentWeekNote: "За последние 7 дней записей нет.",
	statsEmpty:            "За последние 30 дней записей не найдено.",
	statsDBError:          "Не удалось получить статистику из базы данных.",

	cbInvalidValue:  "Некорректное значение",
	cbInvalidData:   "Некорректные данные",
	cbAlreadySaved:  "Уже сохранено",
	cbMealExpired:   "Запись устарела",
	cbMealNotFound:  "Запись не найдена",
	cbSnackNotFound: "Перекус не найден",
	cbSaveError:     "Ошибка сохранения",
	cbSaved:         "Сохранено!",
	cbDeleted:       "Удалено",
	cbCancelled:     "Отменено",
	cbSkipped:       "Пропущено",
	cbUnknownAction: "Неизвестное действие",

	historyHeader: func(page, totalPages, total int) string {
		return fmt.Sprintf("📝 История (стр. %d/%d, всего: %d)\nВыберите запись для редактирования или удаления:", page, totalPages, total)
	},
	historyEmpty:   "Записей пока нет.",
	historyClosed:  "История закрыта.",
	historyDBError: "Не удалось загрузить записи из базы данных.",
	mealDetailText: func(localTime string, before, after int, delta string, nextTarget *int, backdated bool) string {
		var b strings.Builder
		fmt.Fprintf(&b, "🍽 Запись о приёме пищи (%s)\nСытость до: %d/10\nСытость после: %d/10\nИзменение: %s", localTime, before, after, delta)
		if nextTarget != nil {
			fmt.Fprintf(&b, "\nЦель на следующий раз: %d/10", *nextTarget)
		}
		if backdated {
			b.WriteString("\nЗадним числом: да")
		}
		return b.String()
	},
	snackDetailText: func(localTime string, before int, backdated bool) string {
		var b strings.Builder
		fmt.Fprintf(&b, "🍪 Запись о перекусе (%s)\nСытость до: %d/10", localTime, before)
		if backdated {
			b.WriteString("\nЗадним числом: да")
		}
		return b.String()
	},
	editBeforePrompt: func(localTime string, current int) string {
		return fmt.Sprintf("Запись (%s)\nТекущая сытость ДО еды: %d/10\n\nВыберите новое значение (1–10):", localTime, current)
	},
	editAfterPrompt: func(localTime string, current int) string {
		return fmt.Sprintf("Запись (%s)\nТекущая сытость ПОСЛЕ еды: %d/10\n\nВыберите новое значение (1–10):", localTime, current)
	},
	snackEditBeforePrompt: func(localTime string, current int) string {
		return fmt.Sprintf("Перекус (%s)\nТекущая сытость ДО перекуса: %d/10\n\nВыберите новое значение (1–10):", localTime, current)
	},
	editTimePrompt: func(localTime string) string {
		return fmt.Sprintf(
			"Изменение времени записи (текущее: %s).\nВведите новое время в формате ЧЧ:ММ (дата сохранится), ДД.ММ.ГГГГ ЧЧ:ММ или ГГГГ-ММ-ДД ЧЧ:ММ.\n\nДля отмены введите /cancel.",
			localTime,
		)
	},
	snackEditTimePrompt: func(localTime string) string {
		return fmt.Sprintf(
			"Изменение времени перекуса (текущее: %s).\nВведите новое время в формате ЧЧ:ММ (дата сохранится), ДД.ММ.ГГГГ ЧЧ:ММ или ГГГГ-ММ-ДД ЧЧ:ММ.\n\nДля отмены введите /cancel.",
			localTime,
		)
	},
	editTimeInvalid: "Не удалось распознать дату/время. Используйте ЧЧ:ММ, ДД.ММ.ГГГГ ЧЧ:ММ или ГГГГ-ММ-ДД ЧЧ:ММ (например, 13:30 или 10.12.2026 13:30).\n\n" +
		"Для отмены введите /cancel.",
	editTimeFuture: "Это время из будущего. Введите время не позже текущего.\n\n" +
		"Для отмены введите /cancel.",
	editTimeSaved:      "✅ Время записи обновлено.",
	snackEditTimeSaved: "✅ Время перекуса обновлено.",
	deleteConfirmText: func(localTime string, before, after int) string {
		return fmt.Sprintf("🗑 Удалить эту запись о приёме пищи?\n\n%s — %d → %d\n\nЭто действие нельзя отменить.", localTime, before, after)
	},
	snackDeleteConfirmText: func(localTime string, before int) string {
		return fmt.Sprintf("🗑 Удалить эту запись о перекусе?\n\n🍪 %s — %d/10\n\nЭто действие нельзя отменить.", localTime, before)
	},

	export7dLabel: func(from, to string) string {
		return fmt.Sprintf("%s — %s (7 дней)", from, to)
	},
	export30dLabel: func(from, to string) string {
		return fmt.Sprintf("%s — %s (30 дней)", from, to)
	},
	exportAllLabel:  "всё время",
	exportAllStatus: "Выгрузка за всё время",
	exportPeriodStatus: func(label string) string {
		return "Выгрузка за период: " + label
	},
	exportCustomPrompt: "Введите дату или диапазон дат.\n\n" +
		"Примеры:\n" +
		"• 01.11.2026 - 24.11.2026\n" +
		"• 2026-11-01 - 2026-11-24\n" +
		"• 24.11.2026\n\n" +
		"Для отмены введите /cancel",
	exportRangeInvalid: func(reason string) string {
		return fmt.Sprintf(
			"Не удалось распознать период: %s.\n\n"+
				"Примеры формата:\n"+
				"• 01.11.2026 - 24.11.2026\n"+
				"• 2026-11-01 - 2026-11-24\n"+
				"• 24.11.2026\n\n"+
				"Для отмены введите /cancel",
			reason,
		)
	},
	exportCancelledText: "Выгрузка отменена.",
	exportDBError:       "Не удалось получить записи из базы данных.",
	exportEmptyRange: func(period string) string {
		return fmt.Sprintf("За период «%s» записей не найдено.", period)
	},
	exportBuildError: "Не удалось сформировать CSV-файл.",
	exportCaption: func(period string, count int) string {
		return fmt.Sprintf("CSV за период: %s\nЗаписей: %d", period, count)
	},
	exportSendError: "Не удалось отправить CSV-файл.",

	errEmptyRange:         "пустой период",
	errInvalidRangeFormat: "неверный формат даты или диапазона",
	errInvalidStartDate: func(token string) string {
		return fmt.Sprintf("некорректная дата начала %q", token)
	},
	errInvalidEndDate: func(token string) string {
		return fmt.Sprintf("некорректная дата окончания %q", token)
	},
	errEndBeforeStart: "конечная дата меньше начальной",

	adminAccessGranted: func(ttl string) string {
		return fmt.Sprintf("🔐 Права администратора выданы на %s.\nОтправьте /help, чтобы увидеть доступные команды.", ttl)
	},
	adminHelpText: "🛠 Команды администратора:\n" +
		"• /help — показать список команд администратора\n" +
		"• /version — показать версию бота",
	adminVersion: func(version string) string {
		return fmt.Sprintf("Версия бота: %s", version)
	},
}

func messagesFor(loc Locale) localeMessages {
	if loc == LocaleRU {
		return ruMessages
	}
	return enMessages
}

func isRecordMealButton(text string) bool {
	return text == enMessages.btnRecordMeal || text == ruMessages.btnRecordMeal
}

func isRecordSnackButton(text string) bool {
	return text == enMessages.btnRecordSnack || text == ruMessages.btnRecordSnack
}

func isHistoryButton(text string) bool {
	return text == enMessages.btnHistory || text == ruMessages.btnHistory
}

func isExportCSVButton(text string) bool {
	return text == enMessages.btnExportCSV || text == ruMessages.btnExportCSV
}

func formatDateRangeError(loc Locale, err error) string {
	msgs := messagesFor(loc)
	var dateErr *export.InvalidDateError
	switch {
	case errors.Is(err, export.ErrEmptyRange):
		return msgs.errEmptyRange
	case errors.Is(err, export.ErrInvalidRangeFormat):
		return msgs.errInvalidRangeFormat
	case errors.As(err, &dateErr):
		if errors.Is(dateErr.Sentinel, export.ErrInvalidStartDate) {
			return msgs.errInvalidStartDate(dateErr.Token)
		}
		if errors.Is(dateErr.Sentinel, export.ErrInvalidEndDate) {
			return msgs.errInvalidEndDate(dateErr.Token)
		}
	case errors.Is(err, export.ErrEndBeforeStart):
		return msgs.errEndBeforeStart
	}
	return err.Error()
}
