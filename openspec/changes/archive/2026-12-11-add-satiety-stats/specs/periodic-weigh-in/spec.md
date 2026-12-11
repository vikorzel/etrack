# Spec Delta

## MODIFIED Requirements

### Requirement: Interactive weigh-in prompt and cancellation
The system SHALL enter weight-input mode when a user taps the weigh-in inline button, prompt for their current weight with an inline Cancel button, and exit weight-input mode without saving if the user cancels or invokes another command or menu action.

#### Scenario: Tapping weigh-in button prompts for weight
- **WHEN** a user taps the weigh-in inline button on a meal confirmation message
- **THEN** the system answers the callback query, enters weight-input mode for that user, and prompts the user to enter their weight in kilograms with an inline Cancel button

#### Scenario: Cancelling via inline Cancel button
- **WHEN** a user in weight-input mode taps the inline Cancel button
- **THEN** the system exits weight-input mode, does not save a weight record, and confirms cancellation

#### Scenario: Cancelling via command or menu button
- **WHEN** a user in weight-input mode sends `/cancel`, `/start`, `/help`, `/stats`, or taps a main menu button
- **THEN** the system exits weight-input mode and processes that command or menu action normally

## ADDED Requirements

### Requirement: Satiety statistics included in weigh-in report
The system SHALL append the user's satiety statistics summary (matching the `/stats` report format) to the weight-saved confirmation message whenever the user has meal records in the last 30 days, and SHALL omit the satiety statistics section without failing weight persistence when no recent meals exist or when querying meals fails.

#### Scenario: Weigh-in confirmation includes both weight change and satiety statistics
- **WHEN** a user with prior weight records and meals in the last 30 days submits a valid weight
- **THEN** the confirmation message includes the recorded weight, the weight-change report, and the satiety statistics summary

#### Scenario: First weigh-in still includes satiety statistics when meals exist
- **WHEN** a user with no prior weight records but with meals in the last 30 days submits a valid weight
- **THEN** the confirmation message includes the recorded weight and the satiety statistics summary

#### Scenario: Weigh-in succeeds when no recent meals exist or meal query fails
- **WHEN** a user submits a valid weight and either has no meals in the last 30 days or the meal store returns an error
- **THEN** the system still saves the weight, sends the weight confirmation (and weight-change report if prior weights exist), and omits the satiety statistics section
