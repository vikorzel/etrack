# Spec Delta

## Purpose

Allows users to browse their saved meal history, inspect individual meal records, edit satiety ratings and recorded timestamps in place, and delete meal records with confirmation while enforcing per-user ownership.

## ADDED Requirements

### Requirement: Paginated meal history browsing
The system SHALL provide a `/history` command and a main-menu reply keyboard button (`📝 History` / `📝 История`) that display the user's persisted meal records ordered newest-first (`recorded_at` descending, then `id` descending) in pages of 5 records with inline previous/next pagination controls.

#### Scenario: User opens history with recorded meals
- **WHEN** a user with 7 saved meal records sends `/history` or taps the history reply keyboard button
- **THEN** the system displays page 1 containing the 5 most recent meals as selectable inline buttons (each showing local date/time and before→after satiety) along with a "Next" pagination button and a "Cancel" button

#### Scenario: User navigates between history pages
- **WHEN** a user taps the "Next" or "Previous" pagination button on the meal history view
- **THEN** the system updates the message in place to display the requested page of meals and adjusts pagination buttons to hide "Previous" on the first page and "Next" on the last page

#### Scenario: User opens history with no recorded meals
- **WHEN** a user with zero saved meal records sends `/history` or taps the history reply keyboard button
- **THEN** the system replies with an empty-history message and does not show pagination buttons

### Requirement: Meal record detail inspection
The system SHALL display a detail view when a user selects a meal from the history list, showing the meal's local date and time, satiety before, satiety after, signed delta, optional next-meal target, and backdated indicator, together with inline action buttons to edit satiety before, edit satiety after, edit time, delete the record, or return to the history list.

#### Scenario: Selecting a meal opens its detail card
- **WHEN** a user taps a meal button on a history page
- **THEN** the system updates the message to show the meal's formatted details and inline buttons for editing before satiety, after satiety, and time, deleting the meal, and navigating back to the same history page

#### Scenario: Selecting a meal that no longer exists
- **WHEN** a user taps a stale button for a meal ID that has already been deleted or does not belong to that user
- **THEN** the system does not expose any record data and answers the callback with a "meal not found" notice

### Requirement: Editing meal satiety ratings
The system SHALL allow the owning user to update a saved meal's `satiety_before` or `satiety_after` rating using an inline 1–10 scale keyboard, persisting the change immediately and returning to the updated meal detail view.

#### Scenario: Editing satiety before on an existing meal
- **WHEN** a user taps the "Edit before" button on a meal detail card and selects a new rating from 1 to 10
- **THEN** the system updates `satiety_before` on that meal record in storage, answers the callback with a saved confirmation, and displays the updated meal detail card with the recalculated delta

#### Scenario: Editing satiety after on an existing meal
- **WHEN** a user taps the "Edit after" button on a meal detail card and selects a new rating from 1 to 10
- **THEN** the system updates `satiety_after` on that meal record in storage, answers the callback with a saved confirmation, and displays the updated meal detail card with the recalculated delta

#### Scenario: Cancelling a satiety edit returns to detail view
- **WHEN** a user taps "Back" on the 1–10 edit keyboard without choosing a new rating
- **THEN** the system leaves the meal record unchanged and returns to the meal detail card

### Requirement: Editing meal recorded time
The system SHALL allow the owning user to update a saved meal's `recorded_at` timestamp by entering either a 24-hour `HH:MM` time (preserving the meal's existing local date) or a full date and time (`DD.MM.YYYY HH:MM` or `YYYY-MM-DD HH:MM`) in the bot's configured timezone, rejecting malformed or future timestamps with a hint while continuing to await valid input or `/cancel`.

#### Scenario: Updating time with HH:MM preserves the meal's date
- **WHEN** a user taps "Edit time" on a meal recorded on `2026-12-10 13:00` and sends `14:30`
- **THEN** the system updates `recorded_at` to `2026-12-10 14:30` in the bot's timezone, clears the awaiting-input state, and sends the updated meal detail card

#### Scenario: Updating date and time with full timestamp
- **WHEN** a user awaiting edit-time input sends `09.12.2026 19:15` or `2026-12-09 19:15` (not in the future)
- **THEN** the system updates `recorded_at` to that local date and time in the bot's timezone, clears the awaiting-input state, and sends the updated meal detail card

#### Scenario: Future timestamp is rejected
- **WHEN** a user awaiting edit-time input sends a valid time or date-time that is later than the current time in the bot's timezone
- **THEN** the system rejects the input with a future-time hint, leaves the meal unchanged, and continues awaiting valid input or `/cancel`

#### Scenario: Malformed timestamp input is rejected
- **WHEN** a user awaiting edit-time input sends text that does not match `HH:MM`, `DD.MM.YYYY HH:MM`, or `YYYY-MM-DD HH:MM`
- **THEN** the system replies with a format hint, leaves the meal unchanged, and continues awaiting valid input or `/cancel`

#### Scenario: Cancelling time edit clears awaiting state
- **WHEN** a user awaiting edit-time input sends `/cancel` or initiates another command/menu action
- **THEN** the system clears the awaiting-input state without modifying the meal record

### Requirement: Confirmed deletion of meal records
The system SHALL require an explicit inline confirmation step before deleting a saved meal record, and upon confirmation SHALL permanently delete the row from storage scoped to the owning user and return to the meal history list.

#### Scenario: Tapping Delete prompts for confirmation
- **WHEN** a user taps "Delete" on a meal detail card
- **THEN** the system does not delete the record yet and updates the message with a confirmation prompt showing "Confirm delete" and "Back" buttons

#### Scenario: Confirming deletion removes the meal record
- **WHEN** a user taps "Confirm delete" on the confirmation prompt
- **THEN** the system deletes the meal row from storage for that user, answers the callback with a deleted notice, and updates the message to show the remaining meal history (or an empty-history message if no meals remain)

#### Scenario: Cancelling deletion preserves the meal record
- **WHEN** a user taps "Back" on the delete confirmation prompt
- **THEN** the system leaves the meal record intact and returns to the meal detail card

### Requirement: Per-user ownership enforcement
The system SHALL scope all meal lookup, listing, update, and deletion operations to the requesting user's Telegram `user_id` so that a user cannot view, modify, or delete another user's meal records.

#### Scenario: Cross-user edit or delete attempt is rejected
- **WHEN** user B invokes an edit or delete operation referencing a meal ID owned by user A
- **THEN** storage reports the meal as not found, user A's record remains unchanged, and user B receives a "meal not found" callback notice
