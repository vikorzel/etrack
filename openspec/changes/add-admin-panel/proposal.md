# Proposal

## Why

Operators of `meal-bot` currently have no in-chat administrative interface to inspect runtime information (such as which release version is currently deployed) without SSHing into the host or checking logs. Adding a lightweight, passphrase-protected admin panel with time-limited sessions provides a secure, extensible foundation for admin-only bot commands directly in Telegram.

## What Changes

- Add optional admin configuration fields to both PocketBase (`admin_passphrase`, `admin_session_ttl`) and local environment / `.env` (`ADMIN_PASSPHRASE`, `ADMIN_SESSION_TTL`), defaulting the session TTL to `15m` and disabling admin access when no passphrase is configured.
- Detect incoming chat messages matching the configured passphrase, immediately delete the user's passphrase message from the chat, and grant the user an in-memory admin session for the configured duration.
- Add admin-aware `/help` handling so active admins receive a localized list of available admin commands while non-admins continue to receive the standard welcome/help message.
- Add the `/version` admin command to return the bot's build version (populated from the Git tag that triggered the release build via `-ldflags="-X main.version=..."`, defaulting to `"dev"` for local builds).
- Keep admin commands hidden from non-admins (and expired admins) by falling back to the standard unknown-input hint.
- Extend `Sender` with `DeleteMessage` and wire build `version` and admin settings from `cmd/bot/main.go` into `internal/bot.Handler`.

## Capabilities

### New Capabilities
- `bot-admin-panel`: Passphrase-based temporary admin authentication with immediate message deletion, time-limited admin sessions, localized admin `/help` command listing, and the `/version` admin command exposing the build's Git tag version.

### Modified Capabilities
<!-- No existing capability requirements are changing; all new admin messages conform to the existing bot-localization requirements. -->

## Impact

- `internal/config/config.go` and `internal/config/config_test.go`: new `AdminPassphrase` and `AdminSessionTTL` fields, parsing/validation for both PocketBase and env/`.env`.
- `internal/bot/handler.go`, `internal/bot/state.go`, `internal/bot/i18n.go`, new `internal/bot/admin.go`, and `internal/bot/handler_test.go`: `DeleteMessage` on `Sender`, admin session tracking, passphrase interception, admin `/help` and `/version` commands, and localized EN/RU strings.
- `cmd/bot/main.go`: pass `version`, `cfg.AdminPassphrase`, and `cfg.AdminSessionTTL` into `mealbot.NewHandler` (without logging the passphrase).
- `.env.example` and `README.md`: document the new optional admin configuration variables and PocketBase fields.
- `.github/workflows/release.yml`: already injects `-X main.version=${GITHUB_REF_NAME}` on `v*` tag builds; no breaking CI changes required.
