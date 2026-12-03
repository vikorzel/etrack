# bot-admin-panel Specification

## Purpose

Provides a passphrase-protected, time-limited administrative panel inside the Telegram bot with immediate passphrase message removal, localized admin command discovery via `/help`, and build version inspection via `/version`.

## Requirements

### Requirement: Admin panel configuration
The system SHALL support configuring an optional admin passphrase and an optional admin session duration from either the PocketBase configuration record (`admin_passphrase`, `admin_session_ttl`) or local environment / `.env` variables (`ADMIN_PASSPHRASE`, `ADMIN_SESSION_TTL`).

#### Scenario: Empty passphrase disables admin panel
- **WHEN** the configured admin passphrase is empty or omitted
- **THEN** no incoming message can grant admin access and the bot starts normally without error

#### Scenario: Default admin session duration
- **WHEN** the admin session duration is empty or omitted
- **THEN** the system defaults the admin session duration to 15 minutes

#### Scenario: Valid custom admin session duration
- **WHEN** the admin session duration is set to a positive duration string (such as `"30m"` or `"1h"`)
- **THEN** the system uses that duration for granted admin sessions

#### Scenario: Invalid or non-positive admin session duration
- **WHEN** the admin session duration is malformed or less than or equal to zero
- **THEN** configuration loading fails with a descriptive error

#### Scenario: Passphrase is not exposed in startup logs
- **WHEN** the bot starts with an admin passphrase configured
- **THEN** the passphrase value MUST NOT appear in log output

### Requirement: Passphrase authentication and immediate message removal
The system SHALL detect when a user sends a chat message whose trimmed text matches the configured admin passphrase, immediately delete that message from the chat, and grant the user temporary admin access for the configured session duration.

#### Scenario: User sends valid passphrase in chat
- **WHEN** a user sends a message matching the configured admin passphrase
- **THEN** the system immediately requests deletion of that user message from the chat, grants admin access to that user for the configured session duration, clears any pending user input state, and replies with a localized confirmation noting the session duration and `/help`

#### Scenario: Passphrase message deletion fails
- **WHEN** a user sends the valid admin passphrase and Telegram returns an error when deleting the message
- **THEN** the system logs the deletion error without leaking the passphrase and still grants the admin session and sends the confirmation message

#### Scenario: Re-entering passphrase refreshes active session
- **WHEN** a user who already has an active admin session sends the configured admin passphrase again
- **THEN** the system deletes the message and extends the user's admin session expiration to the current time plus the configured session duration

#### Scenario: Passphrase sent while awaiting another input
- **WHEN** a user is awaiting weight or custom date-range input and sends the configured admin passphrase
- **THEN** the system treats it as admin authentication, deletes the message, clears the pending input state, and does not process the passphrase as weight or date-range input

### Requirement: Admin session expiration and isolation
The system SHALL scope admin access per user ID and automatically revoke access once the user's session expiration time is reached.

#### Scenario: Admin access is isolated per user
- **WHEN** user A authenticates with the admin passphrase
- **THEN** user A has admin access while user B does not

#### Scenario: Admin session expires after configured duration
- **WHEN** the configured session duration has elapsed since a user's admin session was granted or refreshed
- **THEN** the user is no longer treated as an admin and must send the passphrase again to regain access

### Requirement: Admin `/help` command listing
The system SHALL respond to `/help` with a localized list of available admin commands when the sender has an active admin session, while preserving standard welcome/help behavior for non-admins.

#### Scenario: Active admin sends `/help`
- **WHEN** a user with an active admin session sends `/help`
- **THEN** the system responds in the user's resolved locale (`en` or `ru`) with a list of available admin commands including `/help` and `/version`

#### Scenario: Non-admin or expired admin sends `/help`
- **WHEN** a user without an active admin session sends `/help`
- **THEN** the system responds with the standard welcome message and main menu without mentioning admin commands

### Requirement: Admin `/version` command
The system SHALL respond to `/version` with the bot's build version (sourced from the Git tag that triggered the release build, or `"dev"` for untagged local builds) when the sender has an active admin session, and hide the command from non-admins.

#### Scenario: Active admin requests version on tagged release build
- **WHEN** a user with an active admin session sends `/version` on a binary built from a Git tag (such as `v1.2.3`)
- **THEN** the system replies in the user's resolved locale with the build version `v1.2.3`

#### Scenario: Active admin requests version on local untagged build
- **WHEN** a user with an active admin session sends `/version` on a binary built without version injection
- **THEN** the system replies in the user's resolved locale with the default version `dev`

#### Scenario: Non-admin or expired admin sends `/version`
- **WHEN** a user without an active admin session sends `/version`
- **THEN** the system does not disclose the version or admin command existence and responds with the standard unknown-input hint
