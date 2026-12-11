# Proposal

## Why

The current satiety statistics report (`/stats` and the satiety summary appended to weigh-in confirmations) is harder to scan than necessary: it shows relative deltas instead of prior absolute values, omits meal counts and medians that help interpret skewed or sparse data, repeats the known `/10` scale suffix on every line, prints trailing `.0` decimals on whole numbers, and uses plain text instead of Telegram's native Rich Message table format.

## What Changes

- Render the satiety statistics report as a Telegram Rich Message (`sendRichMessage`) containing a compact 4-column Markdown table (`Period | Meals | Before (med.) | After (med.)`) for both `/stats` and weigh-in confirmations that include satiety statistics.
- Include the number of recorded meals (`Приёмов` / `Meals`) for each reported period (last 7 days, prior week when non-empty, and last 30 days).
- Replace signed week-over-week and 30-day deltas (`+1.0`, `-0.5`) with absolute values from the comparison periods.
- Compute and display the median satiety alongside the arithmetic mean in each cell (e.g., `4.1 (4)`).
- Remove the `/10` suffix from satiety values in statistics reports.
- Format numeric satiety values to at most one decimal place, omitting `.0` when the rounded value is a whole number (e.g., `8` instead of `8.0`, `4.1` unchanged).
- Omit the prior-week row when no meals exist in `[now - 14 days, now - 7 days)`.

## Capabilities

### New Capabilities

### Modified Capabilities
- `satiety-stats`: Update statistics calculation and report formatting to render a compact Telegram Rich Message table with meal counts, averages and medians, absolute prior-week and 30-day values instead of signed deltas, omitted `/10` suffixes, and trimmed trailing `.0` on whole numbers.

## Impact

- `internal/bot/handler.go`: Extend `Sender` with `SendRichMessage` and add a helper for sending Rich Message Markdown replies with the main menu keyboard.
- `internal/bot/stats.go`: Extend `satietyWindowStats` with median fields, compute medians, replace formatting helpers with `formatSatietyValue`, build the Rich Message Markdown table in `buildSatietyStatsReport`, and send non-empty `/stats` reports via `SendRichMessage`.
- `internal/bot/weight.go`: Send weigh-in confirmations via `SendRichMessage` when a satiety statistics table is appended (keeping `SendMessage` when no satiety stats are attached).
- `internal/bot/i18n.go`: Update EN and RU message templates for the table header, column labels, and period row labels.
- `internal/bot/stats_test.go` and `internal/bot/handler_test.go`: Update mock `Sender` with `SendRichMessage`, update existing assertions, and add unit tests for medians, meal counts, compact table rendering, and integer rounding.
- No database schema or storage API changes; `github.com/go-telegram/bot v1.30.0` already supports `SendRichMessage`.
