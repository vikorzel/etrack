# Tasks

## 1. Satiety Statistics Computation & Formatting

- [x] 1.1 Add median calculation (`medianBefore`, `medianAfter`) to `satietyWindowStats` and `computeSatietyStats` in `internal/bot/stats.go` (handling odd and even meal counts), and verify with unit tests in `internal/bot/stats_test.go` covering odd, even, and single-element windows.
- [x] 1.2 Replace `formatSatietyAvg` / `formatSignedSatietyDelta` with `formatSatietyValue` in `internal/bot/stats.go` that rounds to at most one decimal place and omits `.0` for whole numbers, and verify with unit tests in `internal/bot/stats_test.go` covering whole numbers, `.0` rounding edges (e.g., `7.96` → `"8"`), and fractional values.

## 2. Compact Rich Message Table Templates & Rendering

- [x] 2.1 Update EN and RU satiety statistics message fields in `internal/bot/i18n.go` for the compact 4-column Markdown table (`Period | Meals | Before (med.) | After (med.)` / `Период | Приёмов | До еды (мед.) | После еды (мед.)`) and period row labels, removing `/10` and signed delta templates.
- [x] 2.2 Update `buildSatietyStatsReport` in `internal/bot/stats.go` to render the Markdown table with meal counts and `avg (median)` cells (omitting the prior-week row when empty and handling the 30-day-only fallback), and verify with unit tests in `internal/bot/stats_test.go` for full data (EN/RU), missing prior week, month-only, and empty cases (`go test ./internal/bot -run TestSatietyStats`).

## 3. Rich Message Delivery & Integration Verification

- [x] 3.1 Add `SendRichMessage` to the `Sender` interface and add `sendRichMarkdownWithMainMenu` in `internal/bot/handler.go`; update `handleStatsCommand` in `internal/bot/stats.go` and `handleWeightInput` in `internal/bot/weight.go` to send messages containing a satiety table via `SendRichMessage` (keeping `SendMessage` when no table is present).
- [x] 3.2 Update the mock `Sender` and `/stats` + weigh-in assertions in `internal/bot/handler_test.go` to verify `SendRichMessage` delivery and Markdown table content, then run the full test suite (`go test ./...`) to confirm all tests pass.
