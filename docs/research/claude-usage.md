# Claude Code usage limits and limit resets

Found 2026-12-14 in the Claude Code 2.1.332 binary (`~/.local/share/claude/versions/2.1.332`) and checked live.
The endpoint is internal and undocumented; its shape can change with any Claude Code release.

## Endpoint

```
GET https://api.anthropic.com/api/oauth/usage?cedar_ember=1&skip_spend=1
Authorization: Bearer <claudeAiOauth.accessToken from ~/.claude/.credentials.json>
anthropic-beta: oauth-2025-04-20
User-Agent: claude-cli/<version> (external, cli)
```

- `/usage` in Claude Code calls the same endpoint (`/api/oauth/usage`, with `skip_spend=1` or `at_wall=1` variants).
- `cedar_ember=1` adds the **limit resets** block (`cedar_ember`), the "Limit resets" section of the claude.ai usage
  screen.
- The server only reports resets to the Claude Code CLI surface. With another User-Agent the block says
  `"eligible": false, "ineligible_reason": "surface"`. With `claude-cli/<version> (external, cli)` it says
  `"eligible": true` and lists the grants. The app sends that User-Agent, with the newest installed version.

## Response (fields the app uses)

- `limits[]`: `kind` (`session`, `weekly_all`, `weekly_scoped`), `group` (`session` = 5-hour window, `weekly` = 7 days),
  `percent`, `percent_precise`, `resets_at` (ISO 8601 with offset), `scope.model.display_name` for per-model limits
  (for example "Fable").
- `five_hour`, `seven_day`: older shape with `utilization` and `resets_at`, used when `limits` is missing.
- `meter`: `warning` (75) and `critical` (90) thresholds; the app colours bars with them.
- `cedar_ember`: `eligible`, `ineligible_reason`, `cooldown_until`, and `grants[]` with `label`, `resets_total`,
  `resets_left`, `ends_at`, `paused`, `usable_now`, `clears` (the limits a reset refills, for example `five_hour`).

## Token

The app reads the token on every poll and **never refreshes it**: a refresh rotates the refresh token and could sign
Claude Code out. Claude Code renews the token while it runs (about every 8 hours). When the token has expired the app
says so and makes no request. On `429` it waits for `Retry-After` (default 2 minutes).
