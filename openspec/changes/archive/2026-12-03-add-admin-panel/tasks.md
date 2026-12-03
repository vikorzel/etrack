# Tasks

## 1. Admin Configuration

- [x] 1.1 Add `DefaultAdminSessionTTL` (`15 * time.Minute`), `AdminPassphrase`, and `AdminSessionTTL` to `internal/config/config.go` for both PocketBase (`admin_passphrase`, `admin_session_ttl`) and env/`.env` (`ADMIN_PASSPHRASE`, `ADMIN_SESSION_TTL`), validating positive Go duration strings and defaulting empty TTL to `15m`; verify with unit tests in `internal/config/config_test.go` covering defaults, custom valid durations, invalid/non-positive durations, and empty passphrase for both sources (`go test -v ./internal/config`).
- [x] 1.2 Document `ADMIN_PASSPHRASE` / `ADMIN_SESSION_TTL` in `.env.example` and the corresponding PocketBase fields (`admin_passphrase`, `admin_session_ttl`) and env variables in `README.md`; verify the documented keys match `internal/config/config.go`.

## 2. Admin Panel, Passphrase Handling, and Commands

- [x] 2.1 Extend `Sender` in `internal/bot/handler.go` with `DeleteMessage(ctx context.Context, params *tgbot.DeleteMessageParams) (bool, error)` and add `HandlerOption` functional options (`WithAdmin(passphrase string, ttl time.Duration)` and `WithVersion(version string)` with `"dev"` fallback) plus `adminSessions` state helpers (`grantAdmin`, `isAdmin`) using `h.now`; verify existing tests still compile and pass after updating `fakeSender` in `internal/bot/handler_test.go` (`go test -v ./internal/bot`).
- [x] 2.2 Add localized EN and RU admin messages to `internal/bot/i18n.go` (admin access granted confirmation with TTL and `/help` hint, admin `/help` command list including `/help` and `/version`, and `/version` output); verify both `enMessages` and `ruMessages` populate all new fields with `go test -v ./internal/bot`.
- [x] 2.3 Implement `internal/bot/admin.go` and hook it into `handleMessage` in `internal/bot/handler.go`: constant-time passphrase check before command/pending-input routing, immediate `DeleteMessage` call (logging errors without leaking passphrase), clearing pending input, granting/refreshing admin session, admin-aware `/help`, and admin-only `/version` (falling back to `unknownInputHint` for non-admins/expired admins); verify with unit tests in `internal/bot/handler_test.go` covering passphrase deletion, deletion failure tolerance, session refresh, pending-input preemption, per-user isolation, expiration via mocked clock, EN/RU `/help` for admin vs non-admin, and `/version` for admin (tagged and default `"dev"`) vs non-admin (`go test -v ./internal/bot`).

## 3. Main Entrypoint Wiring and End-to-End Verification

- [x] 3.1 Wire `mealbot.WithAdmin(cfg.AdminPassphrase, cfg.AdminSessionTTL)` and `mealbot.WithVersion(version)` in `cmd/bot/main.go` without logging `cfg.AdminPassphrase`; verify the startup log line omits the passphrase and `go build -ldflags="-X main.version=v1.2.3" ./cmd/bot` succeeds.
- [x] 3.2 Run full project validation (`go vet ./...` and `go test -v ./...`) and confirm all packages pass with zero warnings or failures.
