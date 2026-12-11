# Design

## Context

See [proposal.md](proposal.md) for motivation. Satiety statistics are computed and formatted in `internal/bot/stats.go` using localized templates from `internal/bot/i18n.go`. Both `/stats` and the weigh-in confirmation in `internal/bot/weight.go` call `buildSatietyStatsReport(meals, localNow, msgs)`. The project already depends on `github.com/go-telegram/bot v1.30.0`, which supports Telegram Bot API 10.1 Rich Messages (`Bot.SendRichMessage` with `models.InputRichMessage`).

## Goals / Non-Goals

**Goals:**
- Extend `satietyWindowStats` to hold both arithmetic mean and median for `before` and `after` satiety values alongside `count`.
- Format all satiety statistics values cleanly (max 1 decimal place, no trailing `.0`, no `/10`).
- Render satiety statistics as a compact 4-column Markdown table delivered via Telegram Rich Messages (`SendRichMessage`), showing meal counts (`Приёмов` / `Meals`) and absolute `avg (median)` values per period.

**Non-Goals:**
- Changing the storage layer, SQLite schema, or time-window boundaries (`[now-7d, now]`, `[now-14d, now-7d)`, `[now-30d, now]`).
- Converting unrelated bot messages (meal prompts, errors, empty states, weight-only confirmations) to Rich Messages.
- Changing `/10` formatting in meal-logging prompts/confirmations or next-meal target messages.
- Changing weight-change report formatting.

## Decisions

### 1. Compact 4-column Markdown table via `SendRichMessage`
Use `models.InputRichMessage{Markdown: ...}` sent via `Sender.SendRichMessage` with a compact 4-column Markdown table:

Russian:
```markdown
📊 **Статистика сытости**

| Период | Приёмов | До еды (мед.) | После еды (мед.) |
| --- | ---: | ---: | ---: |
| За 7 дней | 12 | 4.1 (4) | 8.2 (8) |
| Прошлая нед. | 10 | 3.5 (3) | 7.5 (8) |
| За 30 дней | 45 | 3.8 (4) | 7.8 (8) |
```

English:
```markdown
📊 **Satiety stats**

| Period | Meals | Before (med.) | After (med.) |
| --- | ---: | ---: | ---: |
| Last 7 days | 12 | 4.1 (4) | 8.2 (8) |
| Prev. week | 10 | 3.5 (3) | 7.5 (8) |
| Last 30 days | 45 | 3.8 (4) | 7.8 (8) |
```

- When the prior week has 0 meals, the `Прошлая нед.` / `Prev. week` row is omitted.
- When the current 7-day window has 0 meals (month-only fallback), the output starts with `statsNoRecentWeekNote`, followed by a blank line, the `📊` header, and a table containing only the 30-day row.

**Rationale:**
- Native Rich Message tables render cleanly on mobile and desktop Telegram clients without fragile ASCII spacing.
- Using `InputRichMessage.Markdown` keeps `buildSatietyStatsReport` returning a plain `string`, which composes seamlessly with the weigh-in confirmation (`confirmation + "\n\n" + statsReport`) and keeps unit tests simple and readable.
- Labeling the count column `Приёмов` / `Meals` accurately reflects that each meal record holds two satiety ratings (before and after).
- Keeping 4 compact columns (`avg (median)`) avoids horizontal crowding on narrow mobile screens.

**Alternatives considered:**
- *Structured `InputRichBlockTable` blocks*: requires building block trees for both `/stats` and the combined weigh-in confirmation (converting weight lines into `InputRichBlockParagraph` / `InputRichBlockList`), adding boilerplate without visual benefit over `InputRichMessage.Markdown`.
- *6 columns (separate Mean and Median columns for Before/After)*: too wide for comfortable reading on phones.

### 2. Transport interface (`Sender`) & delivery rules
- Add `SendRichMessage(ctx context.Context, params *tgbot.SendRichMessageParams) (*models.Message, error)` to `Sender` in `internal/bot/handler.go` (`*tgbot.Bot` already implements it).
- Add a `sendRichMarkdownWithMainMenu(ctx, s, chatID, locale, markdown)` helper on `Handler`.
- In `handleStatsCommand`: when `buildSatietyStatsReport` returns non-empty Markdown, send it via `sendRichMarkdownWithMainMenu`; when empty or on DB error, keep sending plain text via `sendTextWithMainMenu`.
- In `handleWeightInput`: when `buildSatietyStatsReport` returns non-empty Markdown, append it to `confirmation` and send the combined message via `sendRichMarkdownWithMainMenu`; otherwise keep sending via `sendTextWithMainMenu`.

**Rationale:** Minimizes blast radius — only messages containing a Rich Message table use `SendRichMessage`, while all other flows remain unchanged.

### 3. Median computation
Collect `[]int` slices for `before` and `after` values per window during the single pass in `computeSatietyStats`, then compute the median using `slices.Sort`:
- Odd length `n`: `float64(sorted[n/2])`
- Even length `n`: `float64(sorted[n/2-1]+sorted[n/2]) / 2.0`

**Rationale:** Meal counts over 30 days per user are small (tens to low hundreds), so sorting short `[]int` slices in memory is fast, exact, and requires no new dependencies.

### 4. Numeric formatting helper
Replace `formatSatietyAvg` and remove `formatSignedSatietyDelta` in `internal/bot/stats.go` with `formatSatietyValue(val float64) string`:
- Round to 1 decimal place via `math.Round(val*10) / 10`.
- Normalize `-0.0` to `0`.
- If `rounded == math.Trunc(rounded)`, format as integer (`fmt.Sprintf("%.0f", rounded)`); otherwise format with one decimal (`fmt.Sprintf("%.1f", rounded)`).

**Rationale:** Handles both means and medians uniformly (e.g., `8.0` → `"8"`, `7.96` → `"8"`, `4.14` → `"4.1"`, `3.5` → `"3.5"`).

## Risks / Trade-offs

- [Markdown characters in weigh-in confirmation] → Weight confirmation lines use plain text, dates (`04.12.2026`), bullet `•`, parentheses, and signed numbers (`-0.5 кг`) without Markdown metacharacters (`*`, `_`, `` ` ``, `[`, `]`), so composing them into `InputRichMessage.Markdown` renders cleanly without escaping issues.
- [Older Telegram clients] → Rich Messages require Bot API 10.1-compatible Telegram clients; Telegram servers handle fallback rendering for older clients automatically.
- [Existing tests assert exact `SendMessage` text] → `internal/bot/handler_test.go` mock `Sender` and test assertions for `/stats` and weigh-in with meals will be updated to record and assert `SendRichMessage` calls.
