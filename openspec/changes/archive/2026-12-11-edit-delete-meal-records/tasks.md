# Tasks

## 1. Storage layer meal lookup, pagination, update, and delete

- [x] 1.1 Add `ErrMealNotFound`, `GetMeal`, `ListRecentMeals`, `UpdateMeal`, and `DeleteMeal` to `internal/storage/sqlite.go` enforcing per-user `user_id` scoping and satiety `[1, 10]` validation, and verify with unit tests in `internal/storage/sqlite_test.go` covering pagination order/totals, updating fields while preserving `finished_at`/`backdated`/`next_satiety_target`, deletion, and cross-user isolation (`go test ./internal/storage/...`).

## 2. Localization, keyboards, and handler state

- [x] 2.1 Add English (`en`) and Russian (`ru`) strings for meal history, detail cards, edit prompts, time validation errors, delete confirmation, and `cbMealNotFound` in `internal/bot/i18n.go`, update `welcomeText` and `unknownInputHint`, add `isHistoryButton`, and verify compilation with `go test ./internal/bot/...`.
- [x] 2.2 Update `mainKeyboard` in `internal/bot/keyboards.go` to include the localized History button in a two-row layout, and add inline keyboard builders for the paginated meal history list, meal detail actions, satiety edit scales, and delete confirmation; verify compilation with `go test ./internal/bot/...`.
- [x] 2.3 Extend `MealStore` in `internal/bot/handler.go` and add mutually exclusive `awaitingEditTime` state management (`setAwaitingEditTime`, `getAwaitingEditTime`, cleared by `clearPendingInput` and other setters) in `internal/bot/state.go`; update any test stubs in `internal/bot/handler_test.go` and verify `go test ./internal/bot/...` passes.

## 3. History browsing, editing, and deletion flows

- [x] 3.1 Create `internal/bot/history.go` implementing `/history` / History button entry, paginated list rendering (`history:list:<page>`, `history:close`), and meal detail card view (`history:view:<mealID>:<page>`), wire routing in `internal/bot/handler.go`, and verify with handler tests in `internal/bot/handler_test.go` covering empty history, pagination across pages, detail display, and stale/missing meal callbacks (`go test ./internal/bot/...`).
- [x] 3.2 Implement satiety editing (`history:edit:before`, `history:set:before`, `history:edit:after`, `history:set:after`) and timestamp editing (`history:edit:time` + `handleEditTimeInput` supporting `HH:MM`, `DD.MM.YYYY HH:MM`, and `YYYY-MM-DD HH:MM`, rejecting malformed or future times) in `internal/bot/history.go` and `internal/bot/handler.go`, and verify with handler tests in `internal/bot/handler_test.go` covering successful edits, recalculated delta, date preservation for `HH:MM`, validation hints, and `/cancel` (`go test ./internal/bot/...`).
- [x] 3.3 Implement two-step confirmed deletion (`history:del`, `history:delconfirm`) with page clamping when the last item on a page is removed, and verify with handler tests in `internal/bot/handler_test.go` covering confirmation cancel, confirmed deletion, page clamping, cross-user isolation, and both `en` and `ru` locales (`go test ./internal/bot/...`).

## 4. End-to-end verification

- [x] 4.1 Run the full test suite (`go test ./...`) and `go vet ./...` to confirm all packages build cleanly and all tests pass without regressions.
