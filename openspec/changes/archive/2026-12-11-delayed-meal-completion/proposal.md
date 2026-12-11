# Proposal

## Why

Currently `meal-bot` asks for satiety before and after a meal in a single immediate interaction, which forces users either to guess their post-meal satiety before eating or to remember to log both values afterward. Splitting live meal logging into a two-phase flow—capturing "before" satiety when starting a meal and prompting for "after" satiety after a configurable delay—plus adding a dedicated backdated entry flow makes recordings more accurate while preserving quick catch-up logging.

## What Changes

- **Database schema & migration versioning**:
  - Introduce `PRAGMA user_version`-based SQLite schema migrations in `internal/storage`, replacing ad-hoc `PRAGMA table_info` column checks.
  - Add `pending_meals` table (`id`, `user_id`, `chat_id`, `locale`, `started_at`, `satiety_before`, `remind_at`, `reminded_at`, `status` in `pending | completed | expired | superseded`) where closed rows remain archived rather than deleted.
  - Add `finished_at INTEGER NULL` and `backdated INTEGER NOT NULL DEFAULT 0` columns to `meals` (existing rows keep `finished_at = NULL`, `backdated = 0`).
- **Configuration**:
  - Add `after_question_delay` (minutes, default `20`) to both PocketBase (`after_question_delay`) and environment/`.env` (`AFTER_QUESTION_DELAY`) configuration.
- **Two-phase "now" meal flow**:
  - Add a `🕘 Backdate` (`🕘 Задним числом`) button to the initial "before" satiety keyboard.
  - Selecting "before" satiety silently marks any existing `pending` row for that user as `superseded`, inserts a new `pending_meals` row with `remind_at = now + after_question_delay`, and updates the message to a "Bon appétit" status with `[Already ate, answer now]` and `[Cancel]` buttons.
  - Add a background scheduler ticking roughly every 30 seconds (no quiet hours) that expires `pending` rows older than a fixed 3-hour constant (`started_at + 3h <= now`) and sends "How do you feel now?" satiety-after prompts for due rows (`remind_at <= now` and `reminded_at IS NULL`).
  - Completing a pending meal (either via the reminder or the early-answer button) atomically transitions `pending_meals.status` from `pending` to `completed` and inserts the `meals` row with `recorded_at = started_at`, `finished_at = now`, and `backdated = 0` in a single SQLite transaction, followed by the existing post-save flow (confirmation, next-target comparison, weigh-in prompt, next-target question).
  - Double-taps on already completed prompts answer "Already saved"; taps on expired or superseded prompts (including unanswered reminder messages left in chat after 3 hours) answer "Entry expired".
- **Backdated meal flow**:
  - Tapping `🕘 Backdate` presents `[30 min]`, `[1 h]`, `[2 h]`, and `[Enter time]` buttons.
  - Custom time input parses `HH:MM` as today in the bot's configured timezone and rejects future timestamps with a hint.
  - Once the timestamp is chosen, the user immediately answers "before" then "after" satiety and saves the meal with `recorded_at = chosen_time`, `finished_at = NULL`, and `backdated = 1`.
- **CSV export**:
  - Append `finished_at` and `backdated` columns to exported meal CSV files.
- **Localization**:
  - Localize all new prompts, buttons, reminders, validation hints, and callback answers in English (`en`) and Russian (`ru`).

## Capabilities

### New Capabilities
- `meal-logging`: Two-phase delayed meal logging (`pending_meals` lifecycle, reminder scheduler, atomic completion, 3-hour expiration, superseding), backdated meal entry (preset offsets and `HH:MM` input), `after_question_delay` configuration, and `finished_at`/`backdated` persistence and export.

### Modified Capabilities
- `bot-localization`: Extend localized UI coverage to delayed-meal prompts, scheduled reminders, backdated entry controls/validation errors, and expired-entry callback answers; update the language-neutral CSV header requirement to include `finished_at` and `backdated`.

## Impact

- `internal/storage/sqlite.go` and `internal/storage/sqlite_test.go`: `user_version` migrations, `pending_meals` CRUD/transaction/scheduler queries, `Meal` struct fields (`FinishedAt`, `Backdated`).
- `internal/config/config.go` and `internal/config/config_test.go`: `AfterQuestionDelay` config field, env & PocketBase parsing, validation, and default (`20` minutes).
- `internal/bot/`: `handler.go`, `meal.go`, `keyboards.go`, `state.go`, `i18n.go`, `handler_test.go`, plus a new scheduler/pending-meal runner wired from `cmd/bot/main.go`.
- `internal/export/csv.go` and `internal/export/csv_test.go`: `finished_at` and `backdated` CSV columns.
