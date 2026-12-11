# Design

## Context

See [proposal.md](proposal.md) for motivation and [specs/meal-management/spec.md](specs/meal-management/spec.md) for behavioral requirements.

Currently `SQLiteStore` supports inserting meals (`SaveMeal`, `CompletePendingMeal`), listing meals in a time range (`ListMeals`), fetching the latest meal (`LatestMeal`), counting meals (`CountMeals`, `CountMealsSinceLastWeight`), and setting `next_satiety_target` (`SetMealNextTarget`). There are no methods to fetch a single meal by ID, paginate newest-first, update fields, or delete a meal.

In `internal/bot`, `Handler` routes text commands/reply-keyboard buttons and inline callbacks (`meal:`, `weight:`, `export:`), maintaining mutually exclusive per-user text-input states in `state.go` (`awaitingRange`, `awaitingWeight`, `awaitingBackdateTime`).

## Goals / Non-Goals

**Goals:**
- Provide a compact, mobile-friendly Telegram flow to browse, edit, and delete persisted meal records with minimal taps.
- Require zero SQLite schema migrations.
- Keep all downstream consumers (`/stats`, CSV export, weigh-in interval counts, `LatestMeal`) automatically consistent after edits and deletions.
- Enforce per-user ownership at the storage layer on every lookup, update, and delete.

**Non-Goals:**
- Editing or deleting `pending_meals` (pending meals already have `[Cancel]` and 3-hour expiration).
- Editing `next_satiety_target`, `finished_at`, or `backdated` flags.
- Soft-delete, recycle bin, or undo after confirmed deletion.
- Bulk deletion or editing of `weights` records.

## Decisions

### 1. Hard delete with inline confirmation instead of soft delete
- **Decision**: Permanently delete rows via `DELETE FROM meals WHERE id = ? AND user_id = ?`, gated behind an inline confirmation step (`🗑 Delete` → `✅ Confirm delete` / `⬅️ Back`).
- **Alternative considered**: Adding a `deleted_at` column and filtering every query. Rejected because it requires a v3 schema migration and touches every existing SQL query (`ListMeals`, `LatestMeal`, `CountMeals`, `CountMealsSinceLastWeight`) for little benefit when a confirmation step already prevents accidental taps.

### 2. Storage API additions
- **Decision**: Add four methods to `SQLiteStore` and the `bot.MealStore` interface, plus a sentinel error `ErrMealNotFound`:
  - `GetMeal(ctx, userID, mealID int64) (*Meal, error)` — returns `nil, nil` when not found.
  - `ListRecentMeals(ctx, userID int64, limit, offset int) ([]Meal, int, error)` — returns the requested page ordered `ORDER BY recorded_at DESC, id DESC` along with total meal count for the user.
  - `UpdateMeal(ctx, meal Meal) error` — validates `satiety_before` and `satiety_after` in `[1, 10]` and non-zero `recorded_at`, executes `UPDATE meals SET recorded_at = ?, satiety_before = ?, satiety_after = ? WHERE id = ? AND user_id = ?`, and returns `ErrMealNotFound` if `RowsAffected() == 0`. Preserves `finished_at`, `backdated`, and `next_satiety_target`.
  - `DeleteMeal(ctx, userID, mealID int64) error` — executes `DELETE FROM meals WHERE id = ? AND user_id = ?` and returns `ErrMealNotFound` if `RowsAffected() == 0`.
- **Rationale**: Reuses the existing `idx_meals_user_time` index and keeps all ownership enforcement inside SQL `WHERE` clauses.

### 3. Dedicated `history:` callback protocol
- **Decision**: Route all meal history/edit/delete callbacks under a new `history:` prefix in `Handler.handleCallback`, implemented in a new file `internal/bot/history.go`:
  - `history:list:<page>` — render 0-indexed page (5 meals/page)
  - `history:view:<mealID>:<page>` — render detail card for `mealID`, remembering `<page>` for the Back button
  - `history:edit:before:<mealID>:<page>` — render 1–10 inline scale to edit `satiety_before`
  - `history:set:before:<mealID>:<page>:<val>` — persist updated `satiety_before` and return to detail card
  - `history:edit:after:<mealID>:<page>` — render 1–10 inline scale to edit `satiety_after`
  - `history:set:after:<mealID>:<page>:<val>` — persist updated `satiety_after` and return to detail card
  - `history:edit:time:<mealID>:<page>` — set `awaitingEditTime[userID]` and prompt for text timestamp input
  - `history:del:<mealID>:<page>` — render delete confirmation prompt
  - `history:delconfirm:<mealID>:<page>` — delete meal and render history list (clamping `<page>` if the last item on that page was deleted)
  - `history:close` — dismiss/close the history inline menu
- **Rationale**: Carrying `<page>` in callback data keeps pagination stateless across bot restarts. Longest payload (`history:set:before:9999999999:999:10`, ~36 bytes) is well within Telegram's 64-byte `CallbackData` limit.

### 4. Text input state and timestamp parsing for time editing
- **Decision**: Add `awaitingEditTime map[int64]editTimeState` (`mealID int64`, `page int`) to `Handler` in `state.go`, mutually exclusive with `awaitingRange`, `awaitingWeight`, and `awaitingBackdateTime`, cleared by `clearPendingInput` and `/cancel`.
- **Accepted formats** (interpreted in `h.loc`):
  - `HH:MM` (24-hour, reuses `parseClockHHMM`) → preserves the meal's existing local calendar date (`YYYY-MM-DD`) and updates hour/minute.
  - `DD.MM.YYYY HH:MM` or `YYYY-MM-DD HH:MM` → updates both date and time.
- **Validation**: Rejects timestamps strictly after `h.now().In(h.loc)` with a localized future-time hint; rejects malformed input with a localized format hint. Keeps awaiting input until valid input or `/cancel`.
- **Rationale**: Matches the existing `backdateCustomPrompt` and `exportCustomPrompt` conventions (`DD.MM.YYYY` / `YYYY-MM-DD` and `HH:MM`).

### 5. Main reply keyboard layout
- **Decision**: Arrange `mainKeyboard` in two rows:
  - Row 1: `🍽 Record meal` / `🍽 Записать приём пищи`
  - Row 2: `📝 History` / `📝 История` | `📊 Export CSV` / `📊 Выгрузить CSV`
- **Alternative considered**: Putting all three buttons on one row. Rejected because Russian button labels (`🍽 Записать приём пищи`, `📝 История`, `📊 Выгрузить CSV`) would truncate on narrow mobile screens.

## Risks / Trade-offs

- **[Risk] Stale inline buttons after deletion or concurrent edits** → Every callback fetches the current meal via `GetMeal` or checks `ErrMealNotFound`, answering with a localized "Meal not found" notice instead of failing silently or showing stale data.
- **[Risk] Editing a meal's timestamp reorders pagination** → Acceptable; returning to the meal detail card immediately shows the updated timestamp, and navigating back to `<page>` re-queries the current page from SQLite (clamped to valid bounds).
- **[Risk] Deleting a meal changes `CountMealsSinceLastWeight` or `LatestMeal`** → Desired behavior: counts and stats dynamically reflect the remaining persisted records without any separate cache to invalidate.

## Migration Plan

No database migration or configuration change is required. Deploying the updated binary immediately enables `/history` and the new main-menu button on the next `/start` or menu response (and existing cached reply keyboards continue working).
