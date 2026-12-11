# Proposal

## Why

Users currently have no way to fix accidental taps, wrong satiety ratings, incorrect timestamps, or duplicate meal entries once a meal is saved. Adding in-bot browsing, editing, and deletion of persisted meal records lets users keep their meal history, satiety statistics, and CSV exports accurate without touching the SQLite database manually.

## What Changes

- Add a meal history entry point via a new main-menu reply keyboard button (`📝 History` / `📝 История`) and `/history` command that displays the user's recent saved meal records in reverse chronological order with pagination.
- Add a meal detail view showing the selected meal's timestamp, before/after satiety ratings, delta, optional next-meal target, and backdated indicator, with inline actions to edit or delete the record.
- Support editing a meal's `satiety_before` (1–10 scale), `satiety_after` (1–10 scale), and `recorded_at` timestamp (today `HH:MM` or explicit date + time, rejecting future times) in place.
- Support deleting a meal record with an explicit inline confirmation step before removing the row from SQLite.
- Enforce per-user ownership on all read, update, and delete operations and handle stale callbacks on already-deleted records gracefully.
- Localize all new menus, prompts, buttons, validation hints, and callback responses in both English (`en`) and Russian (`ru`), including cross-locale matching for the new main-menu reply keyboard button.

## Capabilities

### New Capabilities
- `meal-management`: Paginated meal history browsing, meal detail inspection, in-place editing of satiety ratings and timestamp, and confirmed deletion of saved meal records scoped to the owning user.

### Modified Capabilities
- `bot-localization`: Add localized English and Russian UI strings for meal history browsing, editing, and deletion flows, and extend cross-locale reply keyboard button matching to cover the new history button.

## Impact

- **Storage (`internal/storage/sqlite.go`)**: Add `GetMeal`, `ListRecentMeals`, `UpdateMeal`, and `DeleteMeal` methods plus `ErrMealNotFound` sentinel error (no schema migration required).
- **Bot handler (`internal/bot/`)**: Extend `MealStore` interface, add history/edit/delete handlers and keyboards (e.g. `history.go`, `keyboards.go`, `state.go`, `handler.go`), add `awaitingEditTime` input state, and add `en`/`ru` strings in `i18n.go`.
- **Tests (`internal/storage/sqlite_test.go`, `internal/bot/handler_test.go`)**: Add unit and end-to-end handler tests covering pagination, editing fields, timestamp validation, delete confirmation, ownership isolation, stale callbacks, and localization.
