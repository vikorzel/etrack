# Spec Delta

## Purpose

Computes and formats per-user meal satiety averages (before and after meals) over the last 7 days, along with week-over-week deltas and comparisons against the 30-day monthly average, accessible via `/stats` and reusable in other bot reports.

## ADDED Requirements

### Requirement: /stats command displays 7-day satiety averages
The system SHALL handle the `/stats` command by computing and displaying the requesting user's average satiety before meals and average satiety after meals across meals recorded in the rolling 7-day window `[now - 7 days, now]`, rounded to one decimal place.

#### Scenario: User has meals recorded in the last 7 days
- **WHEN** a user with meals recorded in the last 7 days sends `/stats`
- **THEN** the system replies with the user's average satiety before meals and average satiety after meals for the last 7 days (rounded to one decimal place) along with the main menu keyboard

#### Scenario: Command clears pending interactive input
- **WHEN** a user currently awaiting weight input or custom export date range input sends `/stats`
- **THEN** the system clears the pending input state and responds with the `/stats` output

#### Scenario: Statistics are isolated per user
- **WHEN** user A and user B both have recorded meals and user A sends `/stats`
- **THEN** the computed averages include only user A's meals and exclude user B's meals

### Requirement: Week-over-week satiety change comparison
The system SHALL compare the user's current 7-day average satiety before and after meals against the prior 7-day window `[now - 14 days, now - 7 days)` and display the signed difference for each metric whenever at least one meal exists in the prior week.

#### Scenario: Prior week has recorded meals
- **WHEN** a user has meals in both `[now - 7 days, now]` and `[now - 14 days, now - 7 days)` and requests `/stats`
- **THEN** the output shows the signed change (`+`, `-`, or `0.0`) from the prior week's average for both satiety before and satiety after meals

#### Scenario: Prior week has no recorded meals
- **WHEN** a user has meals in `[now - 7 days, now]` but zero meals in `[now - 14 days, now - 7 days)` and requests `/stats`
- **THEN** the output still shows the current 7-day averages and omits or marks unavailable the week-over-week comparison without failing

### Requirement: Monthly average satiety comparison
The system SHALL compute the user's 30-day average satiety before and after meals over `[now - 30 days, now]` and display the monthly average together with the signed difference between the current 7-day average and the 30-day average.

#### Scenario: User has meals in the last 30 days
- **WHEN** a user has meals in `[now - 7 days, now]` and requests `/stats`
- **THEN** the output includes the 30-day average for satiety before and satiety after meals and the signed difference between the 7-day average and the 30-day average

#### Scenario: User has meals in the last 30 days but none in the last 7 days
- **WHEN** a user has zero meals in `[now - 7 days, now]` but at least one meal in `[now - 30 days, now - 7 days)` and sends `/stats`
- **THEN** the system informs the user that no meals were recorded in the last 7 days and still displays the 30-day monthly average satiety before and after meals

### Requirement: Empty state and error handling for /stats
The system SHALL return a localized empty-state message when the user has no meals in the last 30 days, and return a localized error message without crashing if querying meal records fails.

#### Scenario: User has no meals in the last 30 days
- **WHEN** a user with no meals recorded in `[now - 30 days, now]` sends `/stats`
- **THEN** the system replies with a message stating that no meal records are available for statistics

#### Scenario: Storage query fails during /stats
- **WHEN** the underlying meal store returns an error while handling `/stats`
- **THEN** the system logs the error and replies with a localized failure message
