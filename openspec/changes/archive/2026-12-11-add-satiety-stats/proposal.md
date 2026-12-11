# Proposal

## Why

Users currently log meal satiety scores (before and after eating) and periodically record body weight, but they have no quick in-bot way to see their average satiety trends without exporting a CSV and calculating averages externally. Surfacing average satiety before and after meals—along with week-over-week and monthly comparisons—via `/stats` and inside the weigh-in report gives immediate feedback on eating habits and helps users connect satiety patterns with weight changes.

## What Changes

- Add a `/stats` command that computes and displays per-user satiety statistics:
  - Average satiety before meals (last 7 days)
  - Average satiety after meals (last 7 days)
  - Change in both averages compared to the previous week (days 8–14 ago)
  - Comparison of both averages against the monthly average (last 30 days)
- Include the same satiety statistics block in the weigh-in report sent after recording a weight entry, when meal data is available.
- Clear pending interactive states (such as awaiting weight or custom export range) when `/stats` is invoked, consistent with other bot commands.
- Localize all new `/stats` and satiety-report strings in both English (`en`) and Russian (`ru`).

## Capabilities

### New Capabilities
- `satiety-stats`: Computes and formats per-user satiety averages (before and after meals) for the last 7 days, week-over-week deltas against the prior 7-day window, and comparisons against the 30-day average, exposed through the `/stats` command.

### Modified Capabilities
- `periodic-weigh-in`: Append the satiety statistics summary to the post-weigh-in report alongside weight-change comparisons, and cancel weight-input mode when `/stats` is sent.
- `bot-localization`: Render `/stats` responses, empty/error states, and the weigh-in satiety statistics block in the user's resolved locale (`en` or `ru`).

## Impact

- `internal/bot/`: New stats calculation and formatting module (e.g., `stats.go`), command routing in `handler.go`, weigh-in report integration in `weight.go`, localized strings in `i18n.go`, and unit tests in `handler_test.go` / `stats_test.go`.
- `internal/storage/`: No schema changes or new store methods required; existing `ListMeals(ctx, userID, from, to)` supports fetching the 30-day window.
- Dependencies: None.
