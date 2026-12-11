# Tasks

## 1. Localization for Satiety Statistics

- [x] 1.1 Add localized satiety statistics strings and formatting functions (headers, before/after labels, week-over-week and 30-day comparison formatters, no-recent-week note, empty state, and DB error) to `localeMessages`, `enMessages`, and `ruMessages` in `internal/bot/i18n.go`, and verify `go test ./internal/bot/...` compiles cleanly.

## 2. Satiety Statistics Calculation & `/stats` Command

- [x] 2.1 Create `internal/bot/stats.go` implementing rolling window aggregation (`[now-7d, now]`, `[now-14d, now-7d)`, `[now-30d, now]`), signed 1-decimal delta formatting (normalizing `-0.0` to `0.0`), and `buildSatietyStatsReport`, plus unit tests in `internal/bot/stats_test.go` covering full data, missing prior week, 30-day-only meals, empty meals, and rounding/sign edge cases (`go test -v ./internal/bot -run TestSatietyStats`).
- [x] 2.2 Wire `/stats` in `Handler.handleMessage` (`internal/bot/handler.go`) to clear pending inputs and call `handleStatsCommand`, and add handler tests in `internal/bot/handler_test.go` verifying `/stats` output in `en` and `ru`, per-user isolation, pending-input cancellation, empty state, and store error handling (`go test -v ./internal/bot -run TestStatsCommand`).

## 3. Weigh-In Report Integration

- [x] 3.1 Update `handleWeightInput` in `internal/bot/weight.go` to fetch the user's last 30 days of meals best-effort and append `buildSatietyStatsReport` to the weigh-in confirmation message whenever non-empty, logging and omitting on error or empty history.
- [x] 3.2 Add tests in `internal/bot/handler_test.go` verifying weigh-in confirmation includes satiety stats alongside weight-change report, includes satiety stats on first weigh-in when meals exist, omits satiety stats gracefully when no meals exist or `ListMeals` fails, and renders in both `en` and `ru` (`go test -v ./internal/bot -run TestWeight`).

## 4. Verification

- [x] 4.1 Run the full test suite (`go test ./...`) and confirm all packages pass with zero regressions.
