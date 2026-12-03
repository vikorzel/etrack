# Design

## Context

`meal-bot` is a single-binary Go Telegram bot using `github.com/go-telegram/bot`, SQLite for persistence, PocketBase or `.env`/environment variables for configuration (`internal/config`), and an in-memory `Handler` (`internal/bot`) with EN/RU localization (`internal/bot/i18n.go`) and a mockable `Sender` interface for unit tests.

Build version injection is already wired in `.github/workflows/release.yml` (`-ldflags="-s -w -X main.version=${VERSION}"` where `VERSION="${GITHUB_REF_NAME}"` on `v*` tag pushes) and declared as `var version = "dev"` in `cmd/bot/main.go`, but `version` is currently only logged at startup and not passed into `internal/bot.Handler`.

See `proposal.md` for motivation and `specs/bot-admin-panel/spec.md` for behavioral requirements.

## Goals / Non-Goals

**Goals:**
- Support optional admin passphrase and session duration in both PocketBase and env/`.env` config loaders without breaking existing deployments.
- Intercept passphrase messages before any other message routing, delete them immediately via Telegram `deleteMessage`, and grant per-user time-limited admin sessions.
- Structure admin command dispatch in a dedicated `internal/bot/admin.go` file so adding future admin commands is straightforward.
- Expose the build's Git tag version via `/version` and list available admin commands via `/help` for active admins, localized in EN and RU.

**Non-Goals:**
- Persisting admin sessions across bot restarts (sessions are intentionally ephemeral in memory).
- Role-based access control, multiple passphrases, or static admin user ID allowlists.
- Inline admin menus or interactive admin sub-flows (commands are slash-command based for now).
- Changes to the GitHub Actions release pipeline (version injection from Git tags already exists).

## Decisions

### 1. Configuration representation for passphrase and TTL
- **Choice**: Add `AdminPassphrase string` and `AdminSessionTTL time.Duration` to `config.Config`, with `DefaultAdminSessionTTL = 15 * time.Minute`.
  - PocketBase `pbConfigRecord`: `admin_passphrase` (`string`), `admin_session_ttl` (`string`, Go duration syntax such as `"15m"`, `"1h"`).
  - Env / `.env`: `ADMIN_PASSPHRASE`, `ADMIN_SESSION_TTL` (parsed with `time.ParseDuration`).
  - Empty `admin_passphrase` disables admin auth cleanly. Empty `admin_session_ttl` defaults to `15m`. Invalid or `<= 0` TTL fails config loading.
- **Alternatives considered**:
  - Integer seconds (`admin_session_ttl_seconds`): less human-readable in `.env` and PocketBase than `"15m"` / `"1h"`.
  - Requiring `ADMIN_PASSPHRASE` to be non-empty: would break existing deployments upgrading to the new release.

### 2. Constant-time passphrase matching before all other message routing
- **Choice**: In `handleMessage`, check passphrase match (when `h.adminPassphrase != ""`) before command routing, button matching, and pending input (`awaitingWeight` / `awaitingRange`). Use `crypto/subtle.ConstantTimeCompare([]byte(text), []byte(h.adminPassphrase)) == 1`.
- **Rationale**: Prevents accidental echoing or parsing of the passphrase as weight/date input, and avoids timing side-channels. Checking trimmed text handles incidental leading/trailing whitespace from mobile keyboards.
- **Alternatives considered**:
  - A `/admin <passphrase>` command: the user explicitly requested entering the passphrase directly in chat and having the bot immediately remove that message.

### 3. Immediate message deletion via extended `Sender` interface
- **Choice**: Add `DeleteMessage(ctx context.Context, params *tgbot.DeleteMessageParams) (bool, error)` to `bot.Sender` (already satisfied by `*tgbot.Bot`). Call it immediately upon passphrase match; if deletion fails (e.g., Telegram API error or chat permission issue), log the error (never logging the passphrase) and still complete the admin grant.
- **Rationale**: Preserves testability with `fakeSender` in `handler_test.go` and ensures deletion failures do not lock out operators.

### 4. In-memory admin session store using `Handler.now`
- **Choice**: Track active sessions in `adminSessions map[int64]time.Time` on `Handler`, protected by `h.mu` alongside `awaitingRange`/`awaitingWeight`, storing `expiresAt := h.now().Add(h.adminSessionTTL)`. Use `h.now()` for expiration checks (`now.Before(expiresAt)`) and prune expired entries lazily on check/grant.
- **Rationale**: Reuses the existing mutex and injectable `h.now` clock in `Handler`, enabling deterministic expiration tests without sleeping.

### 5. Backward-compatible `Handler` configuration via functional options
- **Choice**: Add `HandlerOption` functional options (`WithAdmin(passphrase string, ttl time.Duration)` and `WithVersion(version string)`) to `NewHandler(store MealStore, loc *time.Location, weighInInterval int, opts ...HandlerOption)`. Default `version` to `"dev"` if empty.
- **Rationale**: Existing `NewHandler` call sites and tests continue to compile without modification, while `cmd/bot/main.go` cleanly wires `mealbot.WithAdmin(cfg.AdminPassphrase, cfg.AdminSessionTTL)` and `mealbot.WithVersion(version)`.

### 6. Command registry and `/help` / `/version` routing
- **Choice**: Put admin logic in `internal/bot/admin.go`.
  - When `cmd == "/help"`: if `h.isAdmin(userID)`, clear pending input and send localized `msgs.adminHelpText` (listing `/help` and `/version`); otherwise keep existing behavior (`msgs.welcomeText` with main menu).
  - When `cmd == "/version"`: if `h.isAdmin(userID)`, clear pending input and send localized `msgs.adminVersion(h.version)`; otherwise fall through to the default `msgs.unknownInputHint` so non-admins cannot probe admin commands.
- **Rationale**: Clean separation of concerns, easy to extend with future admin commands, and zero information disclosure to non-admins.

## Risks / Trade-offs

- **[Telegram group/chat delete permissions]** → In private 1:1 chats with a bot, Telegram allows bots to delete user messages within 48 hours; in group chats, bots need admin delete permissions. If `DeleteMessage` fails, we log the error without exposing the passphrase and still grant the session.
- **[Plaintext passphrase in config]** → Stored in PocketBase / `.env` alongside `TELEGRAM_BOT_TOKEN` with the same trust boundary. Mitigated by never logging `AdminPassphrase` and deleting the chat message immediately upon receipt.
- **[In-memory sessions lost on restart]** → Operators simply re-enter the passphrase after a deploy/restart. Acceptable and arguably desirable for short-lived admin sessions.

## Migration Plan

- Fully backward-compatible: existing `.env` files and PocketBase `configs` records without `admin_passphrase` / `admin_session_ttl` continue to work with admin panel disabled.
- Operators opting in add `admin_passphrase` (and optionally `admin_session_ttl`, default `15m`) to their PocketBase `configs` record or `.env` file and restart the bot.
- Rollback: remove or clear `admin_passphrase` or deploy the previous release binary.
