# OpenCode Go limits, Zen balance and workspace id: how a local app can read them

Researched 2026-12-14 against OpenCode CLI **v2.5.1** on this machine, the public `anomalyco/opencode` repo
(HEAD `681f523`, 2026-12-14), the docs sources in that repo (`services/site/src/docs/content/console/*`), the
OpenCode Console web app bundle served at `https://opencode.ai/console/assets/*`, and live read-only `GET` requests
to `opencode.ai`.

Legend: **VERIFIED** = I called it live and saw the response. **SOURCE** = read in the opencode source or the shipped
JS bundle. **DOCS** = official docs. **GUESS** = inferred, not confirmed.

Personal values are redacted below (`wrk_<id>`, `acc_<id>`, emails, tokens).

---

## TL;DR

| Need | Best method | Auth | Status |
| --- | --- | --- | --- |
| Go limits (5h / weekly / monthly), % and reset times | `GET https://opencode.ai/zen/go/v1/usage` (also served at `/inference/go/v1/usage`) | `Authorization: Bearer <opencode OAuth access token>` | VERIFIED |
| Same, with no token handling | Local opencode server `GET /api/experimental/usage/limits` | HTTP Basic `opencode:<service password>` | VERIFIED |
| Go limits in dollars (used/limit), term dates, "Use balance" flag | `GET https://opencode.ai/console/api/go/status` (internal Console API) | Bearer OAuth access token | VERIFIED (undocumented) |
| Zen balance (prepaid credits) | `GET https://opencode.ai/console/api/billing/status` (internal Console API) | Bearer OAuth access token | VERIFIED (undocumented) |
| Workspace id `wrk_...` | Local DB (`credential.value.metadata.orgID`), or `GET /console/api/v2/me`, or the local-server endpoint above | none / Bearer | VERIFIED |
| "Available resets" / reset credits | **Does not exist** in OpenCode | — | Searched source, docs, Console bundle: not found |

**No browser cookie is needed.** The token to use is the OAuth access token of the CLI's *OpenCode Console* sign-in
(device-code login, shown as `OpenCode  Default` in `opencode auth list`). The Console treats it as a browser
session (`/console/api/v2/me` reports `"credential": {"kind": "session"}`), so the internal Console endpoints the web
UI uses accept it as a Bearer token.

**The API keys in `~/.local/share/opencode/auth.json` (`opencode`, `opencode-go`) are expired.** Every endpoint
answers them with `401 api_key_expired` (`keyKind: "service-account"`). That is probably how the deleted app worked
before: with those keys, which were valid then. Do not build on `auth.json`.

---

## Where the credentials live (local, VERIFIED)

### OpenCode Console OAuth credential (use this)

SQLite `~/.local/share/opencode/opencode.db`, table `credential`:

```sql
SELECT value FROM credential WHERE integration_id = 'opencode' AND active = 1;
```

`value` is JSON:

```json
{
  "type": "oauth",
  "methodID": "device",
  "access": "<39 chars>",
  "refresh": "<39 chars>",
  "expires": 1893456000000,
  "metadata": {
    "server": "https://opencode.ai/console",
    "accountID": "acc_<id>",
    "email": "<email>",
    "orgID": "wrk_<id>",
    "orgName": "Default"
  }
}
```

- `expires` is epoch milliseconds. Tokens last about 30 days.
- `metadata.orgID` **is the workspace id** (`wrk_...`, older workspaces may be `org_...`). `metadata.orgName` is the
  workspace name.
- `metadata.server` is the Console base. Code rewrites the old `https://console.opencode.ai` host to
  `https://opencode.ai/console` (`packages/core/src/console-access.ts`).
- Other rows in the same table: `integration_id='opencode'`, label `API key` (`active=0`), and
  `integration_id='opencode-go'`, label `API key`. These are the same expired keys as in `auth.json`.
- The DB is large (3.4 GB) and in WAL mode. Open it read-only (`file:...opencode.db?mode=ro`, `uri=True`) and run only
  this one indexed query. Do not copy the DB.

**Token refresh: do NOT refresh it yourself.** The refresh grant (`POST {server}/auth/device/token`,
`grant_type=refresh_token`, `packages/core/src/plugin/provider/opencode.ts:146-170`) **rotates the refresh token**. If
your app refreshes, opencode's stored refresh token stops working and the user is signed out of the CLI. Instead:

- Re-read the row on each poll, or when you get a `401`. opencode refreshes and saves it whenever it runs.
- If the token is expired and opencode has not refreshed it, show "open opencode / sign in again"
  (`opencode auth login` → OpenCode).
- Or use the local-server route (next section), which lets opencode handle the token.

### Local opencode background server (alternative, no token handling)

- Registration file: `${XDG_STATE_HOME:-~/.local/state}/opencode/service.json` →
  `{"id","version","url":"http://127.0.0.1:<port>","pid","password"}` (VERIFIED). The port is dynamic unless set with
  `opencode service set port <n>`. Always read `url` from this file.
- `~/.config/opencode/service.json` has the same `password` (VERIFIED equal).
- Auth: HTTP Basic, username `opencode`, password = `password` (`packages/server/src/auth.ts`, VERIFIED).
- The server runs only while the background service is up (`opencode service status` / `opencode service start`).

---

## 1. OpenCode Go usage limits

Go has three windows (DOCS `console/go.mdx` "Usage limits"):

- **rolling** = the 5-hour limit, 20% of the monthly allowance. The window starts at first use and lasts 5 hours.
  Before it starts, `resetsAt` = now + 5h, so the value moves on every call while `percent` is 0.
- **weekly** = 50% of the monthly allowance. Resets **Monday 00:00 UTC**.
- **monthly** = the full allowance. Resets on the **billing-cycle anniversary** (the day and time the subscription
  started), not on the 1st.

### 1a. Public Go usage endpoint (recommended) — VERIFIED + DOCS

```
GET https://opencode.ai/zen/go/v1/usage          (the path the CLI uses)
GET https://opencode.ai/inference/go/v1/usage    (the documented path, same response)
Authorization: Bearer <OAuth access token>       (or a valid, non-expired Go-covered API key)
x-opencode-org-id: wrk_<id>                      (optional; the CLI sends it; works without it, VERIFIED)
Accept: application/json
```

Example response (values changed):

```json
{"usage":{
  "rolling":{"status":"ok","percent":0,"resetsAt":"2030-01-07T15:00:00.000Z"},
  "weekly":{"status":"ok","percent":0,"resetsAt":"2030-01-14T00:00:00.000Z"},
  "monthly":{"status":"ok","percent":42,"resetsAt":"2030-02-05T09:30:00.000Z"}}}
```

| Field | Meaning |
| --- | --- |
| `status` | `ok`, or `rate-limited` once that window is used up (Go refuses requests until it resets). |
| `percent` | Percent of that window's limit used, **whole number 0–100** (rounded down: 42.8% → 42, see 1c). |
| `resetsAt` | ISO 8601 **UTC** (`Z`). Convert to local time in the app. |

Errors (DOCS + VERIFIED): `401` invalid or expired key (`{"error":{"type":"authentication_error","code":"api_key_expired",...}}`);
`403` when the key's workspace has no active Go subscription
(`{"type":"error","error":{"type":"EntitlementError","message":"OpenCode Go subscription required."}}`). Treat `403`
as "no Go plan", like the CLI does.

Response header: `Cache-Control: no-store`. No rate-limit headers were returned.

### 1b. Through the local opencode server — VERIFIED

```
GET {url from ~/.local/state/opencode/service.json}/api/experimental/usage/limits
Authorization: Basic base64("opencode:" + password)
```

or from a shell: `opencode api GET /api/experimental/usage/limits` (this spawns the 270 MB binary; avoid it for
30-second polling).

Example response (values changed):

```json
{
  "location": {"directory": "/home/<user>"},
  "data": {
    "workspace": {
      "id": "wrk_<id>",
      "name": "Default",
      "usageURL": "https://opencode.ai/console/wrk_<id>/activity/overview"
    },
    "go": {
      "rolling": {"percent": 0,  "limited": false, "resetsAt": 1894028400000},
      "weekly":  {"percent": 0,  "limited": false, "resetsAt": 1894579200000},
      "monthly": {"percent": 42, "limited": false, "resetsAt": 1896341400000}
    },
    "budgets": [
      {"id": "rule_legacy_budget_<n>", "limit": 20, "spent": 3.1, "scope": "combined", "per": "set",
       "coverage": "all", "models": [], "vendors": [], "picked": false, "shared": true, "resetsAt": 1896134400000}
    ]
  }
}
```

- `data` is `null` when opencode is not signed in to the Console. `go` is absent when the workspace has no Go plan.
- Times are **epoch milliseconds** (UTC instants). `limited` = `status == "rate-limited"`.
- Money (`limit`, `spent`) is in **USD**.
- Implementation: `packages/core/src/usage-limits.ts`; schema in `packages/schema/src/usage-limits.ts`. Each call makes
  2 upstream requests (Go usage + budgets) in parallel, with a 15 s timeout. Upstream failures come back as a
  `ServiceUnavailableError`.
- It also returns the **workspace id** and the Console **usage page URL**, so no DB access is needed.
- `budgets` are Console *spend limits* (monthly caps an owner sets), **not** the prepaid balance. Budgets reset on the
  1st of each month at 00:00 UTC (DOCS `console/budgets.mdx`). The raw upstream call is
  `GET https://opencode.ai/console/api/policies/current-budgets` (Bearer token; VERIFIED). It returns an array with
  `limitDollars`, `spentDollars` and `resetsAt` as an ISO string. It returns `403` for service-account keys.

### 1c. Go status in dollars (internal Console API, undocumented) — VERIFIED

```
GET https://opencode.ai/console/api/go/status
Authorization: Bearer <OAuth access token>
x-org-id: wrk_<id>        (optional; without it the token's own workspace is used, VERIFIED)
```

The Console web UI uses this endpoint (endpoint group `go`, op `status`, optional query `fresh`, `teamSummary=true`).
Relevant parts of the response (values changed):

```json
{
  "product": "go", "renewalProduct": "go", "billingMonths": 1,
  "termEndsAt": "2030-02-05T09:30:00.000Z",
  "useBalance": false, "cancelAtPeriodEnd": false, "resumability": "renewing", "pausedUntil": null,
  "access": {
    "startsAt": "2030-01-05T09:30:00.000Z", "endsAt": "2030-02-05T09:30:00.000Z",
    "meters": {
      "fiveHour": {"startsAt": null, "resetsAt": null, "limitMicroCents": "1200000000", "usedMicroCents": "0"},
      "week":     {"startsAt": "2030-01-07T00:00:00.000Z", "resetsAt": "2030-01-14T00:00:00.000Z",
                   "limitMicroCents": "3000000000", "usedMicroCents": "0"},
      "month":    {"resetsAt": "2030-02-05T09:30:00.000Z", "limitMicroCents": "6000000000", "usedMicroCents": "2568000000"}
    }
  },
  "hasUsed": true,
  "...": "plus payment method ids, upgrade prices, renewal info (personal; don't log)"
}
```

- Units: **micro-cents as decimal strings** (parse as BigInt or decimal). 1 USD = 10^8 micro-cents. Here the month is
  25.68 / 60.00 "allowance dollars" = 42.8%. The allowance dollars are counted at the plan's reference prices, so
  they are not what you pay ($10/month for Go).
- `fiveHour.startsAt/resetsAt` are `null` when the 5-hour window has not started.
- `useBalance` = whether Go falls back to the Zen balance after a limit is hit.
- Use this if you want "$ used / $ limit" or exact fractions. It is internal and may change without notice, so prefer
  1a for the percentages.

---

## 2. Zen / Console balance (prepaid credits)

No public (documented) API returns the balance. The public Console API v2 (`/console/api/v2`, its `openapi.json` and
`llms.txt`, all fetched live) has no billing or balance endpoint. The opencode CLI never reads the balance. The
balance is only in the Console web UI (the "Billing" card and drawer), which calls the internal endpoints below.
These accept the CLI's OAuth token.

### 2a. `GET /console/api/billing/status` (recommended for balance) — VERIFIED, undocumented

```
GET https://opencode.ai/console/api/billing/status
Authorization: Bearer <OAuth access token>
x-org-id: wrk_<id>        (optional)
Accept: application/json
```

Example response (values changed):

```json
{"billingMode":"prepaid","mode":"pay-as-you-go",
 "balanceMicroCents":"1240000000","creditLimitMicroCents":null,"availableMicroCents":"1240000000",
 "canPurchaseCredits":true,"canEnableAutoRecharge":true}
```

- `balanceMicroCents` / `availableMicroCents`: decimal string, **1 USD = 100,000,000 micro-cents**, so here
  1240000000 → **$12.40**. Show `availableMicroCents` (balance plus any credit limit for invoiced workspaces).
- `billingMode`: `prepaid`, or invoiced (then `creditLimitMicroCents` is set). DOCS `console/billing.mdx`: paid
  requests fail with `402` at zero, and the balance never goes negative.
- Per DOCS, only **owners and admins** see the workspace balance. A plain member probably gets a different response or
  an error (GUESS, not tested; the account used for testing was an owner).

### 2b. `GET /console/api/billing/drawer/status` — VERIFIED, undocumented

This is the same data the "Billing" drawer shows, in one call. The UI caches it for 30 s (`staleTime: 3e4`):

```json
{"admins":[{"name":"<name>","avatarUrl":null}],"hasPaymentMethod":true,
 "billing":{ ...same object as 2a... },
 "autoRecharge":{"enabled":false,"thresholdDollars":5,"rechargeAmountDollars":20,"pending":false,"failureReason":null},
 "funded":true,"overdue":false,
 "budgets":{"workspace":{"policyID":"policy_legacy_budget_<n>","ruleID":"rule_legacy_budget_<n>","limitDollars":20,"spentDollars":3.1},
            "personal":null,"nearLimit":[]},
 "dailySpendMicroCents":"110000000"}
```

`dailySpendMicroCents` = today's spend (here $1.10). The response contains admin names, so don't log it.

Other read-only internal endpoints in the same group (SOURCE, Console bundle, not called): `/api/billing/account`,
`/details`, `/auto-recharge`, `/ledger`, `/invoices`, `/drawer/usage`, and `/api/activity/{usage,go,budgets}`,
`/api/usage/summary`. Do **not** call anything under `/api/billing/credits/*`, `/payment-methods/*`,
`/api/go/subscription/*` or `/api/go/checkout*`: those are writes.

### Does a browser cookie work or help?

Not needed. The Console UI uses a session cookie, but the OAuth access token from the CLI's device login acts as the
same kind of session (`/console/api/v2/me` → `"credential":{"kind":"session"}`, `"effective_role":"owner"`). If the
user ever has no CLI sign-in, the alternative is `opencode auth login` → OpenCode (device-code flow in the browser).
That is better than copying cookies. I did not identify the cookie name, because it was not needed.

API keys: a fresh **personal API key** may also work on these internal endpoints (GUESS, not verifiable, because the
only keys here are expired service-account keys). For the documented Go usage endpoint (1a), a valid personal or
service-account key does work (DOCS).

---

## 3. Workspace id and link

- From the DB: `credential.value.metadata.orgID` (VERIFIED). Also returned by 1b (`data.workspace.id`) and by
  `GET https://opencode.ai/console/api/v2/me` → `workspace.id`, `workspace.name` (VERIFIED, documented public API).
- Link target: the current Console URLs are `https://opencode.ai/console/<wrk_id>/...`. opencode itself links to
  `https://opencode.ai/console/<wrk_id>/activity/overview` (usage page) and `https://opencode.ai/console/<wrk_id>/go`
  (Go page, `packages/schema/src/go-refusal.ts`). The `/keys` page is `https://opencode.ai/console/<wrk_id>/keys`
  (from a live error message).
- `https://opencode.ai/workspace/<wrk_id>` (the old pattern): an anonymous request returns `302` to
  `/console/login`. Whether it redirects to the workspace when signed in is not verified. **Use the `/console/<wrk_id>/...`
  form.**

---

## 4. "Available resets" / reset credits

**Not an OpenCode concept.** I searched:

- the CLI source (`packages/core`, `packages/schema`, `packages/tui`) and the v2.5.1 binary strings,
- every docs page under `console/` (Go, billing, budgets, API),
- the full signed-in Console SPA bundle (~400 JS chunks, all API routes and English strings).

There is no endpoint, field or text about resets you can spend or "available resets". The only reset-related items are:

- each window's `resetsAt` (above), shown in a UI tooltip,
- **Use balance** (`useBalance` in 1c): after a Go limit is hit, Go draws from the Zen balance until the window resets,
- pausing a subscription (`pausedUntil`, `canPause`) and the upgrade credit (`upgradeCreditMicroCents`), which are
  billing features and not limit resets.

The "available resets" idea probably comes from another provider's dashboard.

---

## Polling at 30 s

- **Go usage (1a):** `Cache-Control: no-store`, no rate-limit headers, and no documented limit. opencode's own code
  says checkout polling reads this endpoint "every few seconds", so 30 s is safe. Note: while the 5-hour window has not
  started, `rolling.resetsAt` is "now + 5h" and changes on every call. Show it as "5h window not started", not as a
  countdown (see `fiveHour.startsAt == null` in 1c).
- **Console endpoints (`/console/api/...`):** the documented Console API limit is **300 requests/min per member**
  (DOCS `console/api/management.mdx` "Limits"). The internal endpoints probably share a similar budget (GUESS). 2–3 calls
  every 30 s is about 6/min, far under the limit. The balance changes only with spend, so 60 s is enough; you can also
  poll faster only while Go `%` or daily spend is changing.
- **Local server (1b):** each call makes 2 upstream calls. Polling every 30 s is fine. Use a timeout of at least 20 s
  (the server waits up to 15 s upstream).
- **DB read:** one indexed `SELECT` on a read-only connection per poll is cheap. Do not hold the connection open in a
  write transaction.
- On `401` (token expired or rotated): re-read the DB row once, retry, then show "signed out". Never call the refresh grant.
- Run Go usage and balance requests in parallel. A `403` from Go usage means "no Go plan", not an error.

## Suggested implementation

1. Read the active `opencode` credential from `opencode.db` (read-only) to get `access` and `metadata.orgID`. If it
   is missing, show "Sign in with `opencode auth login`".
2. Every 30 s, in parallel:
   - `GET https://opencode.ai/zen/go/v1/usage` → three windows (`percent`, `status`, `resetsAt` UTC).
   - `GET https://opencode.ai/console/api/billing/status` → `availableMicroCents / 1e8` USD.
3. Link: `https://opencode.ai/console/<orgID>/activity/overview` (or `/go`, `/settings/billing`).
4. Fallback when the token is expired or the DB is unavailable: the local server `GET /api/experimental/usage/limits`
   (Go plus workspace, no balance). The CLI has no balance command.

## CLI commands checked (none show Go limits or balance)

`opencode --help` and these subcommands: `auth` (`list/login/logout/export/import/switch`), `stats` (local token and
cost stats only), `api` (raw local-server requests; this is how 1b works), `debug`, `service`, `serve`, `pair`. No
TUI command shows the balance. The TUI shows Go and budget limits from the same local `UsageLimits` service
(`packages/tui/src/component/usage.tsx`).
