# Spec Delta

## MODIFIED Requirements

### Requirement: Localized bot messages, keyboards, and callback responses
The system SHALL render all user-facing text—including welcome/help, live and backdated meal-logging prompts/reminders/confirmations, periodic weigh-in flows, satiety statistics, reply and inline keyboards, callback answers (including expired-entry notices), and CSV export messages—in the user's resolved locale (`en` or `ru`).

#### Scenario: English user receives English UI
- **WHEN** a user with resolved locale `en` sends `/start`, logs a meal, or exports CSV
- **THEN** all bot messages, reply keyboard buttons, inline keyboard buttons, callback query answers, and CSV export captions are rendered in English

#### Scenario: Russian user receives Russian UI
- **WHEN** a user with resolved locale `ru` sends `/start`, logs a meal, or exports CSV
- **THEN** all bot messages, reply keyboard buttons, inline keyboard buttons, callback query answers, and CSV export captions are rendered in Russian

#### Scenario: Localized date-range validation errors
- **WHEN** a user enters an invalid custom date range while awaiting range input
- **THEN** the validation error message and format examples are rendered in the user's resolved locale (`en` or `ru`)

#### Scenario: Localized weigh-in flow in English and Russian
- **WHEN** a user with resolved locale `en` or `ru` triggers a weigh-in button, enters an invalid or valid weight, or cancels the weigh-in
- **THEN** the weigh-in button label, weight prompt, validation error message, confirmation message, and cancellation text are rendered in the user's resolved locale (`en` or `ru`)

#### Scenario: Localized satiety statistics in /stats and weigh-in report
- **WHEN** a user with resolved locale `en` or `ru` sends `/stats` or completes a weigh-in with recent meal records
- **THEN** the satiety statistics header, labels, comparison lines, empty-state text, and error messages are rendered in the user's resolved locale (`en` or `ru`)

#### Scenario: Localized delayed meal flow and scheduled reminders
- **WHEN** a user with resolved locale `en` or `ru` starts a live meal, receives a scheduled post-meal reminder, taps early-answer, or taps an expired prompt
- **THEN** the waiting message, buttons, scheduled reminder message, and expired/already-saved callback answers are rendered in the user's resolved locale (`en` or `ru`)

#### Scenario: Localized backdated meal flow and time validation errors
- **WHEN** a user with resolved locale `en` or `ru` opens the backdate menu, enters a malformed or future `HH:MM` time, or completes a backdated meal
- **THEN** the backdate button labels, time input prompt, validation hints, and confirmation message are rendered in the user's resolved locale (`en` or `ru`)

### Requirement: Language-neutral CSV file format
The system SHALL keep exported CSV column headers (`id,date,time,recorded_at,satiety_before,satiety_after,delta,finished_at,backdated`) and data formatting unchanged regardless of user locale.

#### Scenario: CSV export headers remain consistent across locales
- **WHEN** a user with locale `en` or `ru` exports meals to CSV
- **THEN** the generated CSV file uses the standard `id,date,time,recorded_at,satiety_before,satiety_after,delta,finished_at,backdated` header row
