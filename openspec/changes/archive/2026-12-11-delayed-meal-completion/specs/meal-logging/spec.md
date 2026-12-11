# Spec Delta

## Purpose

Defines two-phase live meal logging with delayed post-meal satiety reminders, backdated meal logging, pending-meal lifecycle management, and meal metadata persistence and CSV export.

## ADDED Requirements

### Requirement: Configurable after-question delay
The system SHALL support an `after_question_delay` setting specifying the delay in minutes before sending the post-meal satiety reminder, loaded from PocketBase (`after_question_delay`) or environment/`.env` (`AFTER_QUESTION_DELAY`), defaulting to `20` minutes when omitted or zero, and rejecting negative values.

#### Scenario: Default delay when unset
- **WHEN** neither PocketBase nor environment/`.env` sets `after_question_delay` / `AFTER_QUESTION_DELAY`
- **THEN** the system uses `20` minutes as the reminder delay

#### Scenario: Positive delay from environment or PocketBase
- **WHEN** `AFTER_QUESTION_DELAY=30` (env/`.env`) or `after_question_delay: 30` (PocketBase) is configured
- **THEN** the system schedules post-meal reminders 30 minutes after the meal starts

#### Scenario: Invalid delay rejected at startup
- **WHEN** `AFTER_QUESTION_DELAY` is non-integer or negative, or PocketBase `after_question_delay` is negative
- **THEN** configuration loading fails with a descriptive error

### Requirement: Starting a live meal creates a pending meal
The system SHALL present a 1–10 "before" satiety scale along with a backdate button and a cancel button when the user initiates meal logging; selecting a "before" rating SHALL create a `pending` meal record with `started_at = now` and `remind_at = now + after_question_delay`, silently supersede any prior `pending` meal for the same user, and update the message to a waiting state with early-answer and cancel buttons.

#### Scenario: User starts a meal with no existing pending meal
- **WHEN** a user initiates meal logging and taps a satiety-before rating (1–10)
- **THEN** the system inserts a `pending_meals` row with `status = 'pending'`, `started_at = now`, `satiety_before = <rating>`, `remind_at = now + after_question_delay`, and `reminded_at = NULL`, and updates the message to confirm the meal started and show `[Already ate, answer now]` and `[Cancel]` buttons

#### Scenario: Starting a new meal supersedes an existing pending meal
- **WHEN** a user who already has a `pending` meal taps a new satiety-before rating
- **THEN** the existing `pending_meals` row is updated to `status = 'superseded'` without deleting it or notifying the user, and a new `pending` row is created

#### Scenario: Cancelling a pending meal before answering
- **WHEN** a user taps `[Cancel]` on the waiting message for a `pending` meal
- **THEN** the `pending_meals` row is closed without deleting it so no reminder is sent and it can no longer be completed, and the message is updated to indicate cancellation

### Requirement: Scheduled post-meal reminders
The system SHALL run a periodic scheduler (~30-second interval, with no quiet hours) that finds `pending` meals where `remind_at <= now` and `reminded_at IS NULL`, sends a post-meal satiety prompt ("How do you feel now?") with a 1–10 inline keyboard, and records `reminded_at = now`.

#### Scenario: Due pending meal receives reminder
- **WHEN** a `pending` meal has `remind_at <= now`, `reminded_at IS NULL`, and has not exceeded the 3-hour expiration window
- **THEN** the scheduler sends a new message asking for post-meal satiety with a 1–10 scale and sets `reminded_at = now`

#### Scenario: Already reminded meal is not reminded again
- **WHEN** a `pending` meal already has a non-null `reminded_at`
- **THEN** the scheduler does not send a duplicate reminder message

### Requirement: Automatic expiration after 3 hours
The system SHALL treat 3 hours after `started_at` as a fixed (non-configurable) expiration limit: the scheduler SHALL transition `pending` meals with `started_at + 3 hours <= now` to `status = 'expired'` without deleting the rows, and unanswered reminder messages SHALL remain in chat but respond with an "entry expired" notice if tapped afterward.

#### Scenario: Pending meal expires after 3 hours
- **WHEN** 3 hours have elapsed since a `pending` meal's `started_at` without completion
- **THEN** the scheduler updates the row's `status` to `'expired'` and does not delete the row or edit/delete the reminder message in chat

#### Scenario: Tapping a scale button on an expired pending meal
- **WHEN** a user taps a satiety-after button (or early-answer button) for a meal whose status is `'expired'` or whose `started_at + 3 hours <= now`
- **THEN** the system does not insert a meal record and answers the callback with an "entry expired" message

### Requirement: Atomic completion of a pending meal
The system SHALL allow completing a `pending` meal either from the scheduled reminder or via the early-answer button (`[Already ate, answer now]`); selecting the "after" rating SHALL atomically update `pending_meals.status` to `'completed'` (conditioned on `status = 'pending'`) and insert a `meals` row with `recorded_at = started_at`, `finished_at = now`, and `backdated = 0` in a single database transaction, then run the standard post-save workflow.

#### Scenario: Early completion via waiting message
- **WHEN** a user taps `[Already ate, answer now]` on a `pending` meal and then selects a 1–10 "after" rating
- **THEN** the system atomically marks the `pending_meals` row as `'completed'` and inserts a `meals` row with `recorded_at = started_at`, `finished_at = now`, and `backdated = 0`, then displays the meal confirmation, previous next-target comparison (if any), weigh-in prompt (if due), and next-target prompt (if eligible)

#### Scenario: Completion via scheduled reminder
- **WHEN** a user taps a 1–10 "after" rating on the reminder message for a `pending` meal
- **THEN** the system atomically marks the `pending_meals` row as `'completed'` and inserts a `meals` row with `recorded_at = started_at`, `finished_at = now`, and `backdated = 0`, then runs the standard post-save workflow

#### Scenario: Duplicate tap on an already completed pending meal
- **WHEN** a user taps an "after" rating button for a `pending_meals` row that is already `'completed'`
- **THEN** the atomic update affects 0 rows, no duplicate `meals` row is inserted, and the system answers the callback with "Already saved"

### Requirement: Backdated meal logging
The system SHALL allow users to log a past meal via the backdate button on the initial "before" keyboard by choosing a preset offset (`30 min`, `1 h`, `2 h`) or entering a custom `HH:MM` time interpreted as today in the bot's configured timezone, rejecting future times with a hint, and then immediately collecting "before" and "after" satiety ratings to save a meal with `backdated = 1` and `finished_at = NULL`.

#### Scenario: Backdated meal using a preset offset
- **WHEN** a user taps the backdate button, chooses `30 min`, `1 h`, or `2 h`, and selects "before" then "after" satiety
- **THEN** the system immediately saves a `meals` row with `recorded_at = now - offset`, `finished_at = NULL`, and `backdated = 1`, without creating a `pending_meals` row, and runs the standard post-save workflow

#### Scenario: Backdated meal using valid custom HH:MM time
- **WHEN** a user taps the backdate button, chooses `[Enter time]`, sends a valid `HH:MM` time not in the future relative to today in the bot's timezone, and selects "before" then "after" satiety
- **THEN** the system saves a `meals` row with `recorded_at` set to that local time today, `finished_at = NULL`, and `backdated = 1`

#### Scenario: Custom HH:MM time in the future is rejected
- **WHEN** a user awaiting backdated time input sends a valid `HH:MM` time that is later than the current time in the bot's timezone
- **THEN** the system rejects the input with a hint explaining that future times are not allowed and keeps awaiting a valid time (or `/cancel`)

#### Scenario: Malformed custom time input is rejected
- **WHEN** a user awaiting backdated time input sends text that is not a valid `HH:MM` 24-hour time
- **THEN** the system replies with a format hint and keeps awaiting a valid time (or `/cancel`)

### Requirement: Meal metadata persistence and CSV export
The system SHALL persist `finished_at` (nullable Unix timestamp) and `backdated` (boolean/integer flag, default `0`) on `meals`, preserve `finished_at = NULL` and `backdated = 0` for legacy rows during schema migration, and include `finished_at` and `backdated` columns in exported CSV files.

#### Scenario: CSV export includes finished_at and backdated
- **WHEN** meals are exported to CSV
- **THEN** the header is `id,date,time,recorded_at,satiety_before,satiety_after,delta,finished_at,backdated`, where `finished_at` is formatted in RFC3339 in the bot's timezone (or empty when `NULL`) and `backdated` is `1` for backdated meals and `0` otherwise

#### Scenario: Legacy database migrates without losing data
- **WHEN** the store opens an existing SQLite database created before this change
- **THEN** the `meals` table gains `finished_at` (`NULL` for existing rows) and `backdated` (`0` for existing rows), the `pending_meals` table is created, and existing meal and weight records remain intact
