# Design

## Context

See [proposal.md](proposal.md) for motivation and scope.

Currently:
- `MealStore` (`internal/bot/handler.go`, implemented by `storage.SQLiteStore`) already exposes `ListMeals(ctx, userID, from, to)` using a half-open `[from, to)` UTC Unix timestamp range indexed by `(user_id, recorded_at)`.
- `Handler.handleMessage` routes slash commands via `parseCommand(text)` and clears pending interactive inputs via `h.clearPendingInput(userID)`.
- `handleWeightInput` (`internal/bot/weight.go`) saves a weight entry, computes a weight-change report via `buildWeightReport`, and appends it to the confirmation text separated by `"\n\n"`.
- All user-facing copy lives in `localeMessages` (`internal/bot/i18n.go`) with `enMessages` and `ruMessages`.

## Goals / Non-Goals

**Goals:**
- Compute accurate 7-day, prior-week (days 8–14), and 30-day satiety averages (before and after meals) using a single pure helper reusable by both `/stats` and the weigh-in report.
- Avoid changing the `MealStore` interface or SQLite schema.
- Keep weigh-in confirmation resilient: meal-query failures or missing meal history must never block saving or confirming a weight entry.

**Non-Goals:**
- Adding a reply keyboard button for `/stats` (only the `/stats` command and weigh-in report integration are in scope; users can still invoke `/stats` directly or via Telegram command menu).
- Persisting pre-aggregated statistics or adding new SQLite tables/columns.
- Adding custom date-range arguments to `/stats` (fixed 7d / prior-7d / 30d windows).

## Decisions

### 1. Single `ListMeals` query with in-memory window bucketing
- **Decision**: Fetch meals once using `h.store.ListMeals(ctx, userID, &monthStart, nil)` where `monthStart = localNow.AddDate(0, 0, -30)` and partition meals in memory into three windows:
  - **Current week (7d)**: `recorded_at >= localNow.AddDate(0, 0, -7)`
  - **Previous week (prior 7d)**: `localNow.AddDate(0, 0, -14) <= recorded_at < localNow.AddDate(0, 0, -7)`
  - **Monthly (30d)**: `recorded_at >= localNow.AddDate(0, 0, -30)`
- **Rationale**: A user logs ~3–5 meals/day (~90–150 rows over 30 days), so in-memory aggregation is instantaneous, keeps `MealStore` unchanged (no new SQL methods or test mock updates required), and makes the core aggregation function pure and trivial to unit-test.
- **Alternatives considered**: Adding a `GetSatietyStats` SQL aggregation method to `MealStore` — rejected because it expands the store interface and duplicates window logic in SQL.

### 2. Rolling 7-day and 30-day windows via `AddDate`
- **Decision**: Define the windows relative to `localNow := h.now().In(h.loc)` using `AddDate(0, 0, -7)`, `AddDate(0, 0, -14)`, and `AddDate(0, 0, -30)`.
- **Rationale**: Matches `weight.go` (`localNow.AddDate(...)`) and `export.go` (7-day and 30-day periods). Using `-30` days instead of calendar `-1` month guarantees a consistent 30-day window across month boundaries (e.g., February/March) and always strictly contains the 14-day two-week span.
- **Alternatives considered**: Calendar weeks (Monday–Sunday) and calendar months — rejected because on Monday morning or the 1st of the month the current period would abruptly reset to empty.

### 3. Formatting precision and signed deltas
- **Decision**: Display averages to one decimal place (e.g., `3.4/10`, `7.8/10`) and signed deltas to one decimal place with explicit `+` / `-` signs (`+0.4`, `-0.2`, `0.0`), normalizing `-0.0` to `0.0` via `math.Round(delta*10)/10`.
- **Rationale**: Satiety scores are integers in `[1, 10]`; one decimal place gives enough resolution to see meaningful weekly shifts without visual clutter.

### 4. Shared report builder and output structure
- **Decision**: Create `internal/bot/stats.go` with:
  - `computeSatietyStats(meals []storage.Meal, localNow time.Time) satietyStats`
  - `buildSatietyStatsReport(meals []storage.Meal, localNow time.Time, msgs localeMessages) string`
  - `(h *Handler) handleStatsCommand(ctx context.Context, s Sender, chatID, userID int64, locale Locale)`
- **Output structure (English example)**:
  ```text
  📊 Satiety stats (last 7 days):
  • Before meals: 3.4/10 (vs last week: -0.3 | vs 30d avg 3.6: -0.2)
  • After meals: 7.8/10 (vs last week: +0.4 | vs 30d avg 7.5: +0.3)
  ```
  - When no meals exist in the prior week (`[now-14d, now-7d)`), omit the `vs last week` part and show only the 30-day comparison.
  - When no meals exist in the last 7 days but meals exist in the last 30 days, show a note that there are no meals in the last 7 days followed by the 30-day averages (`Before meals`, `After meals`).
  - When no meals exist in the last 30 days, `buildSatietyStatsReport` returns `""`; `/stats` sends `msgs.statsEmpty`, while `handleWeightInput` simply omits the section.
- **Rationale**: One shared formatter guarantees `/stats` and the weigh-in report stay identical in both `en` and `ru` locales.

### 5. Integration into `handleWeightInput`
- **Decision**: In `internal/bot/weight.go`, after appending `buildWeightReport(...)` (if non-empty), query `h.store.ListMeals(ctx, userID, &monthStart, nil)` and append `buildSatietyStatsReport(...)` (if non-empty) separated by `"\n\n"`. On query error, log and continue sending the weight confirmation.
- **Rationale**: Mirrors the existing best-effort `ListWeights` pattern in `handleWeightInput`.

## Risks / Trade-offs

- [Overlap between 7-day and 30-day windows] → Because the 30-day average includes the last 7 days, small-sample users (e.g., only 1 week of data) will see a `0.0` delta vs the 30-day average. This is mathematically expected for a rolling monthly average and clearly communicates that current behavior matches the month's overall average.
- [Longer weigh-in confirmation message] → Keeping the satiety block compact (3 lines) ensures the combined weigh-in confirmation + weight-change report + satiety stats remains readable on mobile screens and well below Telegram's 4096-character limit.
