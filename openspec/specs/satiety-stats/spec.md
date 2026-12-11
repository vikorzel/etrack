# satiety-stats Specification

## Purpose

Computes and formats per-user meal satiety statistics (meal counts, arithmetic means, and medians before and after meals) over the last 7 days, prior week, and last 30 days as a compact Telegram Rich Message table, accessible via `/stats` and reusable in other bot reports.

## Requirements

### Requirement: /stats command displays 7-day satiety averages
The system SHALL handle the `/stats` command by computing and displaying the requesting user's meal count, average satiety, and median satiety before meals and after meals across meals recorded in the rolling 7-day window `[now - 7 days, now]`.

#### Scenario: User has meals recorded in the last 7 days
- **WHEN** a user with meals recorded in the last 7 days sends `/stats`
- **THEN** the system replies with a table row for the last 7 days showing the meal count, average and median satiety before meals, and average and median satiety after meals along with the main menu keyboard

#### Scenario: Median calculation for odd and even meal counts
- **WHEN** a user has an odd number of meals in a window (e.g., before-meal values `2, 4, 9`) or an even number of meals (e.g., `3, 4, 6, 8`)
- **THEN** the system displays the middle sorted value (`4`) for odd counts and the arithmetic mean of the two middle sorted values (`5`) for even counts

#### Scenario: Command clears pending interactive input
- **WHEN** a user currently awaiting weight input or custom export date range input sends `/stats`
- **THEN** the system clears the pending input state and responds with the `/stats` output

#### Scenario: Statistics are isolated per user
- **WHEN** user A and user B both have recorded meals and user A sends `/stats`
- **THEN** the computed averages, medians, and meal counts include only user A's meals and exclude user B's meals

### Requirement: Week-over-week satiety change comparison
The system SHALL compute the user's satiety statistics for the prior 7-day window `[now - 14 days, now - 7 days)` and include a table row with the prior week's meal count and absolute average and median values before and after meals (rather than signed deltas) whenever at least one meal exists in the prior week.

#### Scenario: Prior week has recorded meals
- **WHEN** a user has meals in both `[now - 7 days, now]` and `[now - 14 days, now - 7 days)` and requests `/stats`
- **THEN** the table includes a prior-week row showing its meal count and absolute average and median values for both satiety before and satiety after meals without signed delta values

#### Scenario: Prior week has no recorded meals
- **WHEN** a user has meals in `[now - 7 days, now]` but zero meals in `[now - 14 days, now - 7 days)` and requests `/stats`
- **THEN** the table shows the current 7-day row (and 30-day row) and omits the prior-week row without failing

### Requirement: Monthly average satiety comparison
The system SHALL compute the user's 30-day satiety statistics over `[now - 30 days, now]` and include a table row with the 30-day meal count and absolute 30-day average and median values before and after meals (rather than signed deltas).

#### Scenario: User has meals in the last 30 days
- **WHEN** a user has meals in `[now - 7 days, now]` and requests `/stats`
- **THEN** the table includes a 30-day row with the meal count and absolute 30-day average and median values for satiety before and satiety after meals without signed delta values

#### Scenario: User has meals in the last 30 days but none in the last 7 days
- **WHEN** a user has zero meals in `[now - 7 days, now]` but at least one meal in `[now - 30 days, now - 7 days)` and sends `/stats`
- **THEN** the system informs the user that no meals were recorded in the last 7 days and still displays the 30-day table row with its meal count and absolute average and median satiety before and after meals

### Requirement: Satiety numeric formatting
The system SHALL format satiety averages and medians in statistics reports to at most one decimal place, omitting `.0` when the rounded value is a whole number, and SHALL omit any `/10` scale suffix.

#### Scenario: Whole-number value omits trailing decimal
- **WHEN** a computed satiety average or median rounds to a whole number such as `8.0` or `4.0`
- **THEN** the report displays `8` or `4` without `.0` and without `/10`

#### Scenario: Fractional value keeps one decimal place
- **WHEN** a computed satiety average or median rounds to a non-integer such as `4.1` or `8.2`
- **THEN** the report displays `4.1` or `8.2` with one decimal place and without `/10`

### Requirement: Compact Rich Message table delivery
The system SHALL deliver non-empty satiety statistics reports as a Telegram Rich Message containing a compact 4-column table (period, meal count, before-meal average with median in parentheses, after-meal average with median in parentheses) for both `/stats` and weigh-in confirmations that include satiety statistics.

#### Scenario: /stats sends a Rich Message table when meals exist
- **WHEN** a user with at least one meal in the last 30 days sends `/stats`
- **THEN** the system sends the response via Telegram Rich Messages with a compact 4-column table and the main menu keyboard

#### Scenario: Weigh-in confirmation uses Rich Message when satiety stats are included
- **WHEN** a user submits a valid weight and has meals in the last 30 days
- **THEN** the system sends the combined weight confirmation and satiety statistics table as a Telegram Rich Message

### Requirement: Empty state and error handling for /stats
The system SHALL return a localized empty-state message when the user has no meals in the last 30 days, and return a localized error message without crashing if querying meal records fails.

#### Scenario: User has no meals in the last 30 days
- **WHEN** a user with no meals recorded in `[now - 30 days, now]` sends `/stats`
- **THEN** the system replies with a message stating that no meal records are available for statistics

#### Scenario: Storage query fails during /stats
- **WHEN** the underlying meal store returns an error while handling `/stats`
- **THEN** the system logs the error and replies with a localized failure message
