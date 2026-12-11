# Tasks

## 1. Configuration

- [x] 1.1 Add `DefaultAfterQuestionDelay` (20 minutes) and `AfterQuestionDelay` (`time.Duration`) to `internal/config/config.go`, parsing `AFTER_QUESTION_DELAY` (env/`.env`) and `after_question_delay` (PocketBase) with default 20 and validation rejecting negative/non-integer values; verify with unit tests in `internal/config/config_test.go` (`go test ./internal/config/...`).

## 2. Storage & Schema Migrations

- [x] 2.1 Refactor `NewSQLiteStore` in `internal/storage/sqlite.go` to use `PRAGMA user_version` migrations (v0 → v1 baseline with `meals`, `next_satiety_target`, and `weights`; v1 → v2 adding `finished_at INTEGER` and `backdated INTEGER NOT NULL DEFAULT 0` to `meals` and creating `pending_meals` with indexes); verify both fresh DB creation and legacy v0 DB upgrade preserve data via `internal/storage/sqlite_test.go`.
- [x] 2.2 Extend `storage.Meal` (`FinishedAt *time.Time`, `Backdated bool`) and update `SaveMeal`, `ListMeals`, and `LatestMeal` to read/write `finished_at` and `backdated`; verify round-trip persistence (both NULL and non-NULL `finished_at`, `backdated` 0/1) in `internal/storage/sqlite_test.go`.
- [x] 2.3 Implement `PendingMeal` model, sentinel errors (`ErrPendingMealNotFound`, `ErrPendingMealAlreadyCompleted`, `ErrPendingMealExpired`), and store methods (`CreatePendingMeal` superseding prior pending rows in a transaction, `GetPendingMeal`, `CancelPendingMeal`, `ListDuePendingMeals`, `MarkPendingMealReminded`, `ExpirePendingMeals`, and transactional `CompletePendingMeal`); verify all transitions, double-completion rejection, superseding, and 3-hour expiration in `internal/storage/sqlite_test.go` (`go test ./internal/storage/...`).

## 3. CSV Export

- [x] 3.1 Update `BuildMealsCSV` in `internal/export/csv.go` to append `finished_at` (RFC3339 in `loc`, or empty string when `nil`) and `backdated` (`"1"` / `"0"`) columns to the header and rows; verify with updated and new unit tests in `internal/export/csv_test.go` (`go test ./internal/export/...`).

## 4. Localization & Keyboards

- [x] 4.1 Add English (`en`) and Russian (`ru`) strings in `internal/bot/i18n.go` for delayed-meal waiting/reminder messages, early-answer/backdate/preset-offset/custom-time buttons, custom `HH:MM` prompt and format/future-time validation hints, and expired-entry callback answer; verify `go test ./internal/bot/...` compiles cleanly.
- [x] 4.2 Update `internal/bot/keyboards.go` to add the `🕘 Backdate` button to `satietyBeforeKeyboard` and add keyboards for pending waiting (`[Already ate, answer now]` + `[Cancel]`), pending after-satiety scale, backdate time selection (`[30 min]`, `[1 h]`, `[2 h]`, `[Enter time]`, `[Back]`, `[Cancel]`), and backdated before/after scales.

## 5. Bot Flows & Background Scheduler

- [x] 5.1 Extend `MealStore` interface, `Handler` (`WithAfterQuestionDelay`), and awaiting-input state (`awaitingBackdateTime` mutually exclusive with `awaitingRange` and `awaitingWeight`, cleared on commands) in `internal/bot/handler.go` and `internal/bot/state.go`.
- [x] 5.2 Implement the two-phase live meal flow in `internal/bot/meal.go` (`meal:before:<n>` creates pending meal & edits to waiting message; `meal:pending:now:<id>` opens after-satiety scale; `meal:pending:after:<id>:<n>` atomically completes and runs shared post-save confirmation/target-comparison/weigh-in/next-target flow; `meal:pending:cancel:<id>` closes pending row; expired/already-saved callbacks respond appropriately); verify with unit tests in `internal/bot/handler_test.go`.
- [x] 5.3 Implement the backdated meal flow in `internal/bot/meal.go` and `internal/bot/handler.go` (`meal:backdate:menu`, preset offsets `30m`/`1h`/`2h`, custom `HH:MM` input in bot timezone rejecting malformed and future times, immediate `meal:bd:before` → `meal:bd:after` saving with `backdated = true` and `finished_at = nil`, and shared post-save flow); verify with unit tests in `internal/bot/handler_test.go`.
- [x] 5.4 Implement `ProcessPendingMeals` and `RunPendingMealScheduler` (~30s ticker, fixed 3-hour expiration constant, no quiet hours) in `internal/bot/scheduler.go` and wire `WithAfterQuestionDelay(cfg.AfterQuestionDelay)` plus `go handler.RunPendingMealScheduler(ctx, b)` in `cmd/bot/main.go`; verify reminder dispatch, deduplication (`reminded_at`), 3-hour expiration, and localized reminders in `internal/bot/handler_test.go` (`go test ./internal/bot/...`).

## 6. Integration Verification

- [x] 6.1 Run the full test suite (`go test -race ./...`) and `go build ./cmd/bot` to confirm all packages compile and pass with zero race conditions or regressions.
