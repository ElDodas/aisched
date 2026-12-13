# AI Session Scheduler

**English** · [Español](README.es.md)

A standalone resource-management layer for **Codex** and **Claude Code** subscriptions: it
reads your real quota, keeps history, simulates windows and resets, and tells you when to
work with each provider so that nothing you pay for goes to waste.

---

## The problem it solves

These subscriptions enforce two limits at once: a 5-hour window and a weekly window. The
weekly one is what actually binds.

A week holds 33.6 five-hour windows, but the weekly budget only covers about 6 full Codex
windows. And because 5-hour windows are sequential, burning the weekly budget takes **at
least 30 hours of wall-clock time**: four windows in one day would be twenty hours, and
that does not happen.

On top of that sits the thing that really wastes capacity: **an extraordinary reset is not
redeemed, it is consumed in two phases.**

```
spend the quota  →  redeem the reset  →  spend the fresh quota
```

The first phase is mandatory because a reset cannot be applied to an empty quota: there is
nothing to reset. The second is mandatory because otherwise you redeem a reset you never
use. And both must fit before the expiry date. That is why a reset is lost even when you
remember it exists: it is lost by not starting to spend early enough.

The useful question is not *"can I open a window now?"* but **"what is the last moment I
can start spending and still make use of the reset that expires on the 12th?"**

No existing tool answers that. They all measure; some predict when the current window runs
out; one computes the latest start, but only against the natural reset and it needs a
separate executor. None of them manages expiries.

---

## What it does and what it refuses to do

**It does**: read quota, record history, calibrate real consumption per kind of task,
simulate windows and resets, build a calendar, and expose all of
it through a CLI and an API.

**It does not**, by design:

- It does not run, modify or supervise agents.
- It does not redeem extraordinary resets and does not enable extra spending.
- It does not burn quota to fill gaps: with no useful work pending, it reports the capacity
  that will be lost and proposes nothing.
- It does not replace your existing orchestrator.
- It never writes to the providers: every call is read-only.

---

## Getting started

What you need first:

| Requirement | Why |
|---|---|
| macOS | The desktop app, the notifications and the agents use `launchd` and AppKit. The `aisched` binary itself is portable |
| Go 1.26 or later | To build. No CGO needed |
| Xcode Command Line Tools | Only for the desktop app (`swiftc`) |
| A Codex subscription, a Claude Code one, or both | With no quota to watch, this is useless |
| Having signed in to those tools | Credentials are read where they already live: `~/.codex/auth.json` and the macOS Keychain |

Setup:

```sh
git clone https://github.com/ElDodas/aisched.git
cd aisched
make check                 # build, tests and vet
make install               # installs ~/.local/bin/aisched

mkdir -p ~/.config/aisched
cp config.example.toml ~/.config/aisched/config.toml
$EDITOR ~/.config/aisched/config.toml   # accounts and read permissions

aisched status             # real quota, with provenance and age
aisched plan               # what to do today
make install-app           # optional: menu bar app and web at login
```

The config file decides what gets queried. `allow_codex_api` and `allow_claude_api`
authorise reading the usage APIs; without them only local files are read and the planner
still works, on slightly older data.

Set the optional `[availability]` section to specify local time bands and daily window
limits. Use `weekdays` and `weekend` for the two groups, or a day key such as `friday` to
replace its bands. By default, openings run from 09:00 to midnight with two windows per
day and up to three when quota is at risk. `weekend_mode` accepts `at_risk` (the default),
`always`, or `never`. Set `fill_time` to the effective time it takes you to use a full
window (five hours by default). For each proposed opening, the planned work must fit
within one band. See [the configuration example](config.example.toml).
`aisched serve` rereads availability whenever it rebuilds the plan. Invalid edits leave
the last valid availability in effect and add a warning.

Use `aisched plan --max-windows-per-day 4` or `aisched notify --max-windows-per-day 4` to
set the daily ceiling for all accounts for one run. The ceiling must be a positive
integer at least as large as the effective `windows_per_day`.

### What leaves your machine

Nothing, beyond the quota queries to the providers themselves. The database is a local
SQLite file. The web server listens on loopback and by default accepts requests addressed to
`127.0.0.1`, `localhost` or `[::1]` with an explicit port. There is no telemetry. The
application reads credentials in place and keeps them out of its files and logs.

### What is not finished yet

This is work in progress. Accounts without usable history fall back to inherited estimates
(16 points per window for Codex and 13 for Claude). Whether redeeming a reset restarts the
weekly clock is still unverified, and the shared-account policy (`mixed`) is not in the
engine yet. The real state of each phase is in [`ROADMAP.md`](ROADMAP.md).

---

## Usage

```sh
make install              # build and install ~/.local/bin/aisched
aisched status            # quota per account, with source and age
aisched plan              # what to do now: today's target, capacity at risk, resets
aisched archive           # move redundant history older than 30 days
aisched serve             # web at http://127.0.0.1:8742 (this machine only)
aisched notify --dry-run  # the notification it would send now, without sending it
make install-agents       # notifications every 15 min and web at login (launchd)
make uninstall-agents     # turn them off
make install-app          # menu bar app in ~/Applications, at login
```

Run `aisched archive` explicitly to move redundant samples older than 30 days
to `history-archive.db` beside the main database. It keeps at least one sample
per hour and account, all changes in usage, window state and reset inventory,
and each window's endpoints. The command reports the count and capture-time
range moved. Use `--format json` for structured output.

The LaunchAgents use `--log-file` for `serve.log` and `notify.log` in `~/.local/share/aisched/`, with rotation at 1 MiB and one `.1` backup each. Launchd captures uncaught output in `*.launchd.log` in the same directory.

The desktop app (`desktop/macos`, ADR-005) is called **Planificador Cuotas IA** and is a
native `.app` of about 200 KB: a menu bar icon carrying each account's instruction, and a
window with the same web interface. `aisched` remains the name of the binary and of the
repository. If `aisched serve` is not answering, the app starts it. It only needs the
Command Line Tools.

`~/.config/aisched/config.toml` needs `allow_codex_api = true` and
`allow_claude_api = true` to read the usage APIs (GET requests only). Without them, only
local files are read.

### View the web interface from your phone

On the Mac, add the Tailscale hostname and HTTPS port to the top level of `config.toml`
and restart `aisched serve`. The server continues to listen on loopback.

```toml
serve_allowed_hosts = ["mac.example.ts.net:8742"]
```

Run `tailscale serve --bg --https=<port> http://127.0.0.1:8742` on the Mac, replacing
`<port>` with the HTTPS port in the configured entry. From your phone on the same
tailnet, open the HTTPS URL with that exact hostname and port, for example
`https://mac.example.ts.net:8742`.

---

## HTTP API

`aisched serve` serves `GET /v1/accounts`, `/v1/capacity`, `/v1/resets` and `/v1/risk`.
Each credit in `/v1/risk` includes the conservative estimate (`value`) and the estimate
at the recommended pace (`value_at_ceiling`).
Each account includes its last known authentication status and the time it changed.
The `auth` field is null until an authentication status has been observed.
Dates in `/v1` responses use UTC with `Z`. Inherited window point seeds have a null `observed_at`.
Use `?account=<id>` to filter capacity or reset inventory. The routes use the same
host check and refresh interval as the web plan. Go consumers can import
`github.com/eldodas/aisched/api/v1` and use `Client{BaseURL: "http://127.0.0.1:8742"}`.

`POST /v1/fit` (`Client.Fit` in Go) takes `account_id`, `estimated_points` in weekly
percentage points, and the estimate's `source`, `observed_at` and `confidence`.
It uses the account-wide session and weekly quota, including the configured weekly
reserve for mixed accounts. It reports `window_points` with its origin and interval,
and `margin` with the nominal surplus and its bounds after the estimated consumption.
The interval uses the configured ratio as a fixed input or the available calibration
bounds. When the ratio lacks a bound, the quota itself limits the range. An inherited
seed can give a nominal surplus even when the decision is `fits: null`.
`fits` is true if the lower margin is nonnegative, false if the upper margin is negative,
and null if the interval is inconclusive or the input is unknown. For unknown input,
`margin` is also null. The check is read-only and uses the shared plan cache.

---

### Capacity reservations

Active reservations reduce the nominal margin and both bounds returned by `POST /v1/fit`.
`GET /v1/capacity` reports their total points as `held_points` and their count as
`held_reservations` per account.

`POST /v1/reservations` takes `account_id`, positive `points` in weekly percentage
points, positive integer `ttl_seconds`, the same provenance fields as `fit`, and
optional `project` and `task` labels. It returns `201` with the generated `id`,
`state: "held"`, effective `expires_at` and the remaining margin. Expiry is capped
at six hours and at the weekly reset if that window has started. A rejected request
returns `409` with `fits: false` for insufficient capacity or `fits: null` for an
unknown decision.

`GET /v1/reservations?account=<id>` lists active reservations. The account filter is
optional. `DELETE /v1/reservations/{id}` releases a hold and returns its terminal
state, including on retries. An unknown ID returns `404`. Creation and release
require an explicit loopback `Host`, while the list also honors `serve_allowed_hosts`.

### Declared consumption

`POST /v1/consumption` takes `account_id`, `client_event_id`, `points` in weekly
percentage points (including zero), and the provenance fields `source`,
`observed_at`, and `confidence`. Optional fields are `reservation_id`, `project`,
`task`, `model`, `role`, `started_at`, and `ended_at`. Only a loopback `Host`
may write. The first submission returns `201`; a retry for the same account and
event returns the original record with `200`. A linked reservation closes with
the write. An inactive reservation yields `409`.

`GET /v1/consumption` lists records newest first by creation time. The `account`
filter is optional, `from` and `to` are inclusive RFC3339 bounds, and `limit`
defaults to 100 and is capped at 1000. An unknown account returns `404`.

### Contract tests for Go consumers

Import `github.com/eldodas/aisched/api/v1/v1test` and call `v1test.New(t, state).Client()`
to run tests against the same handlers and planning engine as `aisched serve`. The client
uses an in-memory HTTP transport and a temporary SQLite database isolated from your live
accounts. Use `Advance` to test reservation expiry and `Update` to change the observed quota
and refresh the plan. The package example reserves capacity, records consumption against the
reservation, and checks the recovered margin. Run `go test ./api/v1/v1test` for the
contract suite.

## Planning model

| Concept | Value | Note |
|---|---|---|
| Normal pace | Up to 2 windows a day, 09:00–00:00, weekdays | Each natural week without a redemption spreads its remaining quota until its next reset. Extra windows go on the last eligible days. |
| Ceiling | 3 windows a day | For a week without a redemption, add a third weekday window where needed, then open weekend windows only if weekday capacity still falls short. |
| Points per full window | Per account | Configuration, observed calibration, or inherited seed (16 Codex, 13 Claude). |
| Useful expiry | min(declared expiry, natural reset) | A reset is worth nothing past the weekly reset that refills you anyway |
| Pacing with a reset credit | Spread the weekly balance and planned credits over open days until the useful expiry | Add weekend windows or a third daily window when needed. If the spread cannot fit, use the ceiling and report the partial value at normal pace. |
| Redeem assumption | redeeming does **not** restart the week | Conservative default until verified from history. An explicit `--redeem-restarts-week=true` / `--redeem-restarts-week=false` takes precedence. |

The CLI and web show estimated planned points, points lost at resets, points carried
into the following week, and days with exhausted quota. Both cover four local
Monday–Sunday weeks starting with the current one.
The web calendar switches between two and four Monday–Sunday weeks, with or without
planned redemptions. It remembers the selected horizon.

The report shows the effective pace. Natural weeks without a redemption always spread
work through the next reset, including today’s target. A planned redemption can bring
work forward when it restarts the weekly clock.

Set `points_per_window` in an account's `[[account]]` block to override calibration.
The value is in weekly percentage points per full session and must be greater than zero
and at most 100. Both `aisched plan` and `aisched status` show the source of the value.
Observed calibration includes the window count, the date of the first observation, and
an interval that reflects provider rounding. When all observed weekly increments round
to zero, the planner uses the inherited seed and reports the resolution limit.
Both commands show the account where the effect of redemption on the weekly clock was
learned when the estimate comes from another account with the same provider.

Everything the engine derives from an uncalibrated estimate is labelled as estimated in the
output. That is deliberate: a planner that hides its assumptions cannot be corrected.

---

## Architecture

Five separate layers: collection, persistence, planning, presentation and execution. The
engine does not depend on the interface.

Written in **Go**: a static binary, no runtime dependencies, fit for cron.

```
cmd/aisched       →  status · collect · plan · serve · notify
internal/engine   →  burn rate · window simulation · expiries · planner
internal/store    →  SQLite, append-only history
internal/collect  →  Codex API · Codex rollouts · Claude statusline · Claude API
desktop/macos     →  menu bar app (Swift, AppKit + WebKit)
```

Details and decisions in [`ARCHITECTURE.md`](ARCHITECTURE.md).

### Where the data comes from

| Provider | Primary source | Fallback |
|---|---|---|
| Codex | Usage and reset-credit APIs, verified live | session rollouts on disk, no network |
| Claude | OAuth usage API, the only route to resets | statusline snapshot via `claude-hud` |

No third-party tool is installed. Extraordinary resets are **detected and recommended**;
they are never redeemed automatically.

---

## Documentation

The documents below are in Spanish.

| File | Contents |
|---|---|
| [`RESEARCH.md`](RESEARCH.md) | Research, real quota mechanics, analysis of existing tools, alternatives and MVP |
| [`FEATURES.md`](FEATURES.md) | What every feature is supposed to do, and how to verify it (Spanish) |
| [`ARCHITECTURE.md`](ARCHITECTURE.md) | Architecture, data model and decisions (ADRs) |
| [`ROADMAP.md`](ROADMAP.md) | Phases, goals, deliverables and progress |
| [`TASKS.md`](TASKS.md) | Tasks, priorities and dependencies |
| [`CONTRACT.md`](CONTRACT.md) | The `/v1` API contract for consumers such as the software factory (Spanish) |
| [`CHANGELOG.md`](CHANGELOG.md) | What changed |
| [`AGENTS.md`](AGENTS.md) | Shared instructions for coding agents |
| [`CLAUDE.md`](CLAUDE.md) | Claude Code specific instructions |

---

## Building

`aisched version` prints the commit, UTC build time and source tree state.
`GET /v1/version` and the web footer show the same information for the serving process.
Builds without linker flags report `dev` and an unknown tree state. After
`make install`, restart any running `aisched serve` process to load the new build.

Requires Go 1.26+ and access to the module proxy to resolve dependencies.

```sh
go mod tidy
make fmt
make check
mkdir -p bin
CGO_ENABLED=0 go build -o bin/aisched ./cmd/aisched
./bin/aisched --help
```

`go.mod` pins the direct dependencies, Cobra and a CGO-free SQLite driver. `make check`
runs build, tests with coverage, and vet.

```sh
./bin/aisched status
./bin/aisched status --format json
./bin/aisched status --account personal-claude
./bin/aisched collect
./bin/aisched collect --since 2026-11-25T00:00:00Z --format json
```

Both commands store new readings idempotently. `collect` can be driven from cron. If every
source for a provider is missing, the output keeps the historical figure, shows its
original date and the remedies, and exits with code 1. JSON is written on partial failures
too. A missing figure is reported as unknown, never as zero.

---

## Configuration

Configuration is read from `$XDG_CONFIG_HOME/aisched/config.toml` (by default
`~/.config/aisched/config.toml`). See [`config.example.toml`](config.example.toml). The
supported subset is the global keys and the `[[account]]` tables of the example, with
quoted strings, single-line string lists and comments on their own lines. Write the global
keys before the first account.

| Variable | What it overrides |
|---|---|
| `AISCHED_CONFIG` | Config path |
| `AISCHED_DB` | SQLite database; defaults to `$XDG_DATA_HOME/aisched/aisched.db` |
| `AISCHED_CLAUDE_SNAPSHOT` | Snapshot; defaults to `$XDG_DATA_HOME/aisched/claude-usage.json` |
| `AISCHED_CODEX_AUTH` | OAuth credentials; defaults to `~/.codex/auth.json` |
| `AISCHED_CODEX_SESSIONS` | Rollout directory; defaults to `~/.codex/sessions` |
| `AISCHED_ALLOW_CODEX_API` | Explicit opt-in to the internal Codex API (`true`/`false`) |
| `AISCHED_ALLOW_CLAUDE_API` | Explicit opt-in to the internal Claude API (`true`/`false`) |
| `AISCHED_TIMEOUT` | Total timeout of an API collector, default `30s` |
| `AISCHED_FRESHNESS` | Local staleness threshold, default `5m` |

If `XDG_DATA_HOME` is unset, `~/.local/share` is used. Environment variables win over the
file. The internal APIs are **off by default** and need their option set explicitly. Tokens
are never refreshed: an authentication error asks you to sign in through the provider's own
CLI. Claude needs `user:profile`; `claude setup-token` is not enough. Version detection
uses `codex --version` or `claude --version`; Keychain access uses `security` on macOS. No
command modifies the providers' own configuration.

For Claude, the API takes precedence per account. When it is disabled, fails, or returns no
windows, `status` names the `claude-hud` fallback and the reason. If the snapshot omits a
window still live according to the API, its last value is kept with the original source and
date, marked stale. The reset inventory carries its own source and date; a historical
inventory is marked stale.

For both providers, the monitor records a `discard_reason` when usage drops within the
same reset date and limit. The view retains the previous value for that window and
publishes the healthy windows. If the confirmed reset inventory for the same account
and source falls by one, a second compatible reading can confirm the drop. An explicit
plan change establishes a new comparison baseline.

### Accounts and weekly reserve

With no `[[account]]` tables, `personal-codex` and `personal-claude` are used with the
existing global paths. Declaring accounts replaces the implicit list. In per-account paths,
`~/` expands to the home directory and relative paths resolve from the working directory.
Each Claude account uses its own `snapshot` and the Keychain service derived from
`config_dir`. For Codex, `config_dir` holds `auth.json` and `sessions`; if omitted, the
global paths are used. The SQLite migration assigns earlier history to the two personal
accounts by provider.

`status` names the account and its policy in text and in JSON. For `mixed` accounts,
`reserved_points` sets the weekly reserve in percentage points. The surplus is what remains
of the weekly limit after subtracting usage and the reserve, floored at zero. With no
reserve configured, the configuration is reported as incomplete.

### Reading rollouts

The fast path sorts by modification time the rollouts of the seven days ending at the most
recent session directory. If it finds no samples, it steps back day by day until it does.
An active session started before that range can fall outside the fast path; to import it,
use `collect --since`, which filters by event date across the whole history.

The weekly safeguard holds back a drop to ≤1 % when it falls more than one point before the
natural reset. It is published after a later capture with non-decreasing usage and the same
anchor (60 s tolerance). While it is pending, the window keeps its previous source and date
and the output includes `pending_weekly_reset` and a warning.

---

## Third-party projects used or studied

All MIT licensed. None is installed as a dependency: their schemas and algorithms are
reused, with attribution.

- [`steipete/CodexBar`](https://github.com/steipete/CodexBar) — implementation reference:
  endpoint schemas, precedence order of Claude sources, and the doubtful-reset safeguard.
- [`Nejilu/quota-burn-for-t3`](https://github.com/Nejilu/quota-burn-for-t3) — origin of the
  decision loop that computes the latest start, and of the seed values.
- [`FlukRocker/claude-quota-planner`](https://github.com/FlukRocker/claude-quota-planner) —
  algorithmic reference for burn rate and calibration.
- [`ceptln/quota-burner`](https://github.com/ceptln/quota-burner) — design reference for the
  task queue state machine.
- [`ccusage/ccusage`](https://github.com/ccusage/ccusage) — reference for token and cost
  history.

The full analysis, including what is reused and what is not, is in `RESEARCH.md`.

---

## License

MIT. See [`LICENSE`](LICENSE).
