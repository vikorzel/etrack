## Purpose

Provides Telegram `language_code`-based localization for `meal-bot`, supporting English (`en`, default) and Russian (`ru`) across all user-facing messages, keyboards, callback responses, and validation errors.

## Requirements

### Requirement: Locale resolution from Telegram language_code
The system SHALL resolve the user's active locale from Telegram's `language_code` field on incoming messages and callback queries, supporting only `en` and `ru`, with `en` as the default fallback.

#### Scenario: Empty or missing language_code defaults to English
- **WHEN** a user sends a message or callback query with an empty or missing `language_code`
- **THEN** the system resolves the locale to `en`

#### Scenario: Unsupported language_code defaults to English
- **WHEN** a user sends a message or callback query with an unsupported `language_code` (such as `"de"`, `"es"`, or `"uk"`)
- **THEN** the system resolves the locale to `en`

#### Scenario: Exact supported language_code selects matching locale
- **WHEN** a user sends a message or callback query with `language_code` `"ru"` or `"en"` (case-insensitive)
- **THEN** the system resolves the locale to `"ru"` or `"en"` respectively

#### Scenario: Regional tag normalizes to base language
- **WHEN** a user sends a message or callback query with a regional tag such as `"ru-RU"` or `"en-US"`
- **THEN** the system resolves the locale to `"ru"` or `"en"` respectively

### Requirement: Localized bot messages, keyboards, and callback responses
The system SHALL render all user-facing text—including welcome/help, live and backdated meal-logging prompts/reminders/confirmations, meal history/edit/delete flows, periodic weigh-in flows, satiety statistics, reply and inline keyboards, callback answers (including expired-entry and meal-not-found notices), and CSV export messages—in the user's resolved locale (`en` or `ru`).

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

#### Scenario: Localized meal history, editing, and deletion flows
- **WHEN** a user with resolved locale `en` or `ru` opens meal history, inspects a meal detail card, edits satiety or timestamp (including invalid/future time errors), or confirms meal deletion
- **THEN** all list headers, empty states, pagination buttons, detail labels, edit prompts, confirmation prompts, and callback answers are rendered in the user's resolved locale (`en` or `ru`)

### Requirement: Cross-locale reply keyboard button matching
The system SHALL recognize reply keyboard button presses for recording a meal, browsing meal history, and exporting CSV regardless of which supported locale's button label was sent.

#### Scenario: Tapping localized or previously cached menu button
- **WHEN** a user taps `"🍽 Record meal"` / `"🍽 Записать приём пищи"`, `"📝 History"` / `"📝 История"`, or `"📊 Export CSV"` / `"📊 Выгрузить CSV"`
- **THEN** the system triggers the corresponding meal-logging, meal-history, or CSV-export flow and replies in the user's current resolved locale

### Requirement: Language-neutral CSV file format
The system SHALL keep exported CSV column headers (`id,date,time,recorded_at,satiety_before,satiety_after,delta,finished_at,backdated`) and data formatting unchanged regardless of user locale.

#### Scenario: CSV export headers remain consistent across locales
- **WHEN** a user with locale `en` or `ru` exports meals to CSV
- **THEN** the generated CSV file uses the standard `id,date,time,recorded_at,satiety_before,satiety_after,delta,finished_at,backdated` header row
