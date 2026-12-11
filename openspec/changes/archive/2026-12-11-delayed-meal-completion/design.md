# Design

## Context

`meal-bot` is a single-binary Go Telegram bot backed by a single-connection SQLite database (`internal/storage/sqlite.go`), inline-keyboard state handlers (`internal/bot/`), env/PocketBase configuration (`internal/config/config.go`), and CSV export (`internal/export/csv.go`). See `proposal.md` for motivation and scope, and `specs/meal-logging/spec.md` and `specs/bot-localization/spec.md` for behavioral contracts.

Currently:
- `NewSQLiteStore` runs `CREATE TABLE IF NOT EXISTS` statements plus an ad-hoc `PRAGMA table_info(meals)` check for `next_satiety_target`.
- Meal logging is purely synchronous: `meal:before:<n>` immediately shows `meal:after:<before>:<n>`, which calls `SaveMeal` with `RecordedAt = now`.
- There are no background goroutines other than `tgbot.Bot.Start(ctx)`.

## Goals / Non-Goals

**Goals:**
- Migrate SQLite schema management to `PRAGMA user_version` cleanly and idempotently for both fresh and existing databases.
- Persist `pending_meals` with full status history (no row deletions) and atomic completion into `meals`.
- Run a lightweight, testable background scheduler (~30s tick) tied to the bot's `context.Context` lifecycle.
- Keep callback payloads compact (< 64 bytes) and share post-save logic between live and backdated flows.
- Preserve existing `en`/`ru` localization across interactive and background-scheduled messages.

**Non-Goals:**
- Quiet hours / do-not-disturb windows for reminders (explicitly excluded).
- Making the 3-hour expiration window configurable (explicitly a constant).
- Editing or deleting unanswered reminder messages in chat when a pending meal expires.
- Supporting backdated dates other than today for custom `HH:MM` input.

## Decisions

### 1. SQLite Schema Versioning via `PRAGMA user_version`

Replace ad-hoc column probing with numbered migrations tracked by `PRAGMA user_version`:
- **Version 0 → 1 (baseline)**: Ensure `meals` (including `next_satiety_target`, adding it if missing on a pre-versioned DB) and `weights` tables and their indexes exist, then set `PRAGMA user_version = 1`.
- **Version 1 → 2 (delayed & backdated meals)**:
  - `ALTER TABLE meals ADD COLUMN finished_at INTEGER;`
  - `ALTER TABLE meals ADD COLUMN backdated INTEGER NOT NULL DEFAULT 0;`
  - Create `pending_meals` table and indexes:
    ```sql
    CREATE TABLE IF NOT EXISTS pending_meals (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        user_id INTEGER NOT NULL,
        chat_id INTEGER NOT NULL,
        locale TEXT NOT NULL DEFAULT 'en',
        started_at INTEGER NOT NULL,
        satiety_before INTEGER NOT NULL CHECK(satiety_before BETWEEN 1 AND 10),
        remind_at INTEGER NOT NULL,
        reminded_at INTEGER,
        status TEXT NOT NULL CHECK(status IN ('pending', 'completed', 'expired', 'superseded'))
    );
    CREATE INDEX IF NOT EXISTS idx_pending_meals_user_status ON pending_meals(user_id, status);
    CREATE INDEX IF NOT EXISTS idx_pending_meals_status_remind ON pending_meals(status, remind_at);
    ```
  - Set `PRAGMA user_version = 2`.

Each migration step runs inside a transaction so partial upgrades cannot leave the DB in an inconsistent state.

*Alternative considered*: Continuing with `PRAGMA table_info` checks per column. Rejected because adding `finished_at`, `backdated`, and future columns becomes error-prone and noisy compared to `user_version`.

### 2. Storing `chat_id` and `locale` on `pending_meals`

The user-specified core columns (`id, user_id, started_at, satiety_before, remind_at, reminded_at, status`) are supplemented with `chat_id` and `locale`:
- `chat_id`: Ensures the scheduler can deliver reminders to the exact chat where the meal was started (even if not a 1:1 assumption).
- `locale`: Persists the user's resolved `en`/`ru` locale so scheduled reminders render in the right language even across bot restarts.

*Alternative considered*: Caching `chat_id`/`locale` in memory. Rejected because a bot restart during the 20-minute wait would lose the user's locale and fail to localize the reminder.

### 3. Pending Meal Status Transitions & Cancellation

Allowed `status` values remain strictly `pending | completed | expired | superseded`, with no row deletions:
- Creating a new pending meal runs in a transaction: `UPDATE pending_meals SET status = 'superseded' WHERE user_id = ? AND status = 'pending'` followed by `INSERT INTO pending_meals (...) VALUES (..., 'pending')`.
- Tapping `[Cancel]` on a waiting/reminder message transitions `status` from `'pending'` to `'superseded'` (closed by user action without expiring).
- Expiration (3-hour constant `PendingMealExpiration = 3 * time.Hour`) transitions `status` from `'pending'` to `'expired'` when `started_at <= now - 3h`.

### 4. Atomic Completion Transaction & Expiry Guard

Completing a pending meal executes in a single SQLite transaction (`CompletePendingMeal(ctx, userID, pendingID, satietyAfter, now, expiryCutoff)`):
1. Query the row by `(id, user_id)` to read `started_at`, `satiety_before`, and `status`.
2. If not found → return `ErrPendingMealNotFound`.
3. If `status == 'completed'` → return `ErrPendingMealAlreadyCompleted`.
4. If `status != 'pending'` → return `ErrPendingMealExpired`.
5. If `started_at + 3h <= now` (expired before the 30s scheduler tick ran) → `UPDATE pending_meals SET status = 'expired' WHERE id = ? AND status = 'pending'`, commit, and return `ErrPendingMealExpired`.
6. Execute `UPDATE pending_meals SET status = 'completed' WHERE id = ? AND user_id = ? AND status = 'pending'`. If `RowsAffected() == 0`, roll back and return `ErrPendingMealAlreadyCompleted`.
7. Execute `INSERT INTO meals (user_id, recorded_at, finished_at, backdated, satiety_before, satiety_after, next_satiety_target) VALUES (?, ?, ?, 0, ?, ?, NULL)` with `recorded_at = started_at` and `finished_at = now`.
8. Commit and return the created `mealID` and `started_at`.

Because `SQLiteStore` uses `db.SetMaxOpenConns(1)` and the status check + update + insert occur inside one transaction, concurrent double-taps or a simultaneous scheduler expiration tick cannot produce duplicate `meals` rows.

### 5. Background Scheduler Design

Add a scheduler loop on `Handler` (or a small helper in `internal/bot/scheduler.go`):
- Constant `pendingMealTickInterval = 30 * time.Second` and `pendingMealExpiration = 3 * time.Hour`.
- `ProcessPendingMeals(ctx context.Context, s Sender)` performs one deterministic pass:
  1. `ExpirePendingMeals(ctx, now.Add(-pendingMealExpiration))` — marks stale `pending` rows as `expired` first, so rows that expired during bot downtime never receive a belated reminder.
  2. `ListDuePendingMeals(ctx, now)` — returns `pending` rows with `remind_at <= now AND reminded_at IS NULL`.
  3. For each due row, sends the localized "How do you feel now?" message with the 1–10 inline keyboard (`meal:pending:after:<id>:<1..10>` + cancel) to `chat_id`. On send success, calls `MarkPendingMealReminded(ctx, id, now)`. On send failure, logs the error and leaves `reminded_at` NULL so the next tick retries until either delivery succeeds or the 3-hour expiry closes it.
- `RunPendingMealScheduler(ctx context.Context, s Sender)` runs `ProcessPendingMeals` once on startup and then on every 30-second ticker until `ctx.Done()`.
- `cmd/bot/main.go` starts `go handler.RunPendingMealScheduler(ctx, b)` right before `b.Start(ctx)`.

Exposing `ProcessPendingMeals` lets unit tests verify reminders, retries, and expiration deterministically with a mocked clock and mocked `Sender`.

### 6. Callback Data & Backdated State

All callback data strings remain well under Telegram's 64-byte limit:
- **Live flow**:
  - `meal:before:<1..10>` — starts pending meal, edits message to waiting text + `[Already ate, answer now]` (`meal:pending:now:<id>`) and `[Cancel]` (`meal:pending:cancel:<id>`).
  - `meal:pending:now:<id>` — validates row is still `pending` and not expired, edits message to satiety-after keyboard (`meal:pending:after:<id>:<1..10>` + cancel).
  - `meal:pending:after:<id>:<1..10>` — calls `CompletePendingMeal`, then runs shared post-save workflow.
  - `meal:pending:cancel:<id>` — cancels `pending` row (status → `'superseded'`), edits message to cancelled.
- **Backdated flow**:
  - `meal:backdate:menu` — shows `[30 min]` (`meal:backdate:offset:30`), `[1 h]` (`meal:backdate:offset:60`), `[2 h]` (`meal:backdate:offset:120`), `[Enter time]` (`meal:backdate:custom`), `[Back]` (`meal:back`), `[Cancel]` (`meal:cancel`).
  - `meal:backdate:offset:<mins>` — computes `ts = now.Add(-mins * time.Minute).UTC().Unix()`, edits message to backdated before keyboard (`meal:bd:before:<ts>:<1..10>`, back to `meal:backdate:menu`, cancel).
  - `meal:backdate:custom` — sets `awaitingBackdateTime[userID] = true` (clearing `awaitingRange` and `awaitingWeight`), prompts for `HH:MM`.
  - Text message while `isAwaitingBackdateTime(userID)`: parses `HH:MM` strictly (`00:00`–`23:59`) on today's date in `h.loc`. Rejects malformed strings with format hint, rejects `parsed.After(now.In(h.loc))` with future-time hint, and on valid input clears the awaiting flag and sends the backdated before keyboard (`meal:bd:before:<ts>:<1..10>`).
  - `meal:bd:before:<ts>:<before>` — edits message to backdated after keyboard (`meal:bd:after:<ts>:<before>:<1..10>`, back to `meal:bd:back:<ts>`, cancel).
  - `meal:bd:after:<ts>:<before>:<after>` — deduplicates via `claimSaveKey`, saves meal with `RecordedAt = time.Unix(ts, 0).UTC()`, `FinishedAt = nil`, `Backdated = true`, and runs the shared post-save workflow.

### 7. Configuration & CSV Export

- `internal/config/config.go`:
  - Add `DefaultAfterQuestionDelay = 20 * time.Minute` (or `DefaultAfterQuestionDelayMinutes = 20`) and `AfterQuestionDelay time.Duration` on `Config`.
  - Parse `AFTER_QUESTION_DELAY` (integer minutes) from env/`.env` and `after_question_delay` (int minutes) from PocketBase `pbConfigRecord`. Value `0` or unset defaults to `20` minutes; negative values return a validation error (matching `weigh_in_interval` conventions).
  - Pass via `mealbot.WithAfterQuestionDelay(cfg.AfterQuestionDelay)` option on `Handler` (defaulting to `config.DefaultAfterQuestionDelay`).
- `internal/export/csv.go`:
  - Update header to `id,date,time,recorded_at,satiety_before,satiety_after,delta,finished_at,backdated`.
  - Format `finished_at` as `m.FinishedAt.In(loc).Format(time.RFC3339)` when non-nil, else `""`.
  - Format `backdated` as `"1"` when `m.Backdated` is true, else `"0"`.

## Risks / Trade-offs

- **Bot downtime > 3 hours**: A pending meal started before downtime will be expired on the startup tick before any reminder is sent, preventing confusing late reminders. → Mitigated by ordering expiration before reminder dispatch in `ProcessPendingMeals`.
- **Telegram delivery failure on reminder**: If Telegram returns a transient error when sending a reminder, `reminded_at` stays `NULL` and the next 30-second tick retries. If a user blocked the bot, retries stop once the 3-hour expiration window passes. → Acceptable trade-off without extra retry-counter state.
- **Midnight boundary for custom `HH:MM`**: Typing `23:50` at `00:05` is treated as `23:50` today (in the future) and rejected, matching the explicit spec requirement ("трактуется как сегодня в таймзоне бота, а время из будущего отклоняется"). → Documented in hint message; users can use preset offsets (`30 min`, `1 h`, `2 h`) across midnight.

## Migration Plan

1. Deploy the new binary. On startup, `NewSQLiteStore` detects `PRAGMA user_version = 0` on existing databases, runs v1 (no-op on existing tables/columns) and v2 (adds `finished_at` and `backdated` to `meals`, creates `pending_meals` and indexes), and sets `PRAGMA user_version = 2`.
2. Existing `meals` rows automatically have `finished_at = NULL` and `backdated = 0`.
3. Optionally configure `AFTER_QUESTION_DELAY` (env/`.env`) or `after_question_delay` (PocketBase); if omitted, the bot defaults to 20 minutes.
4. Rollback: previous binary versions ignore unknown columns (`finished_at`, `backdated`) and the `pending_meals` table because existing queries select explicit column lists, though `user_version` remains `2`.
