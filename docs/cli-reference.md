# CLI Reference

This document describes the current public CLI surface implemented in `cmd/icu/`.
It is intentionally based on shipped behavior, including a few help-text quirks and exact flag spellings.

## Global Behavior

- Auth is required for every resource except `config`.
- Global help is available through `icu help`, `icu --help`, and `icu -h`.
- A bare resource defaults to `show` if that resource has a `show` action, for example `icu athlete`.
- A bare resource without `show` prints resource help, for example `icu activities`.
- `activity` and `shared-event` support id-first parsing. Example: `icu activity i123 show`.
- Long flags prefer hyphen-case. Snake_case spellings are normalized for compatibility where applicable, and API query fields are converted back to snake_case internally.
- Download commands return raw bytes, not wrapped JSON.
- The global `--output` preference exists in config resolution, but current commands mostly emit JSON regardless of that preference.

## Global Flags

- `--api-key KEY`: overrides all other API key sources
- `--athlete-id ID`: overrides all other athlete ID sources
- `--base-url URL`: API base URL; overrides the `ICU_BASE_URL` env var; default `https://intervals.icu`. Accepted by every command (it is stripped before per-command flag validation). Commands that call the API print `Warning: using the real intervals.icu API ...` on stderr whenever the URL points at intervals.icu or a subdomain. May also be given before the resource (`icu --base-url URL athlete show`). HTTP redirects that change scheme or host are refused. Does not apply to Open-Meteo (use `--no-weather` on `activity estimate-power`/`estimate-power-backtest` against the mock; no other command fetches weather or accepts `--no-weather`) or Zepp: `zepp login`/`zepp token` take their own `--zepp-base-url`, other `zepp` commands use the `ZEPP_*` settings; the global `--base-url` never reaches Zepp. Use it with the local mock (`scripts/rc-mock.sh`, see README "Testing against the mock").
- `--output json|csv|table`: persisted and resolved, but not broadly wired into current command renderers

## Help Quirks

- `athlete plan` and `weather config` help show an optional literal `update` token.
  The implementation does not require it.

## activities

- `list`
  Invocation: `icu activities list --oldest DATE --newest DATE [--fields f1,f2] [--limit N] [--route_id ID]`
  Notes: `--route_id` is supported by the implementation even though it is omitted from help text. Activity JSON includes Intervals load fields such as `icuTrainingLoad`, and when provided by the API also exposes HR-derived `hrLoad`, `hrLoadType`, and `trimp`. When `--fields` is omitted, output additionally includes wave-4's nine emit-only fields (`polarizationIndex`, `ssCp`, `ssWPrime`, `ssPMax`, `carbsUsed`, `carbsIngested`, `icuRollingFtpDelta`, `powerField`, `icuHrr`) whenever the API returns them for that activity — see `docs/analysis.md`'s "Emit-Only Activity Fields" section; none of these feed any analysis output.
  Example: `icu activities list --oldest 2026-05-01 --newest 2026-05-31 --limit 50`

- `get`
  Invocation: `icu activities get <id1> [id2 ...]`
  Notes: multiple IDs are joined into a single request path. No `--fields` restriction — output includes wave-4's nine emit-only fields (see `list`, above) whenever the API returns them, plus `note` (Stage 6 R5) for a D-24 STRAVA stub — the `_note` upstream sends alongside a stub's other four keys (e.g. "STRAVA activities are not available via the API"), carried through verbatim (`omitempty`) rather than dropped.
  Example: `icu activities get i123 i456`

- `upload`
  Invocation: `icu activities upload <file> [--name NAME] [--description DESC] [--external_id ID] [--device_name NAME] [--paired_event_id ID]`
  Notes: current code expects `--description` and underscore spellings such as `--external_id`; help text still mentions `--desc` and `--external-id`.
  Example: `icu activities upload ride.fit --name "Morning Ride" --external_id garmin-123`

- `csv`
  Invocation: `icu activities csv`
  Notes: returns raw CSV bytes from the API.
  Example: `icu activities csv > activities.csv`

- `search`
  Invocation: `icu activities search <query> [--limit N]`
  Notes: searches by name or `#tag`.
  Example: `icu activities search "#vo2" --limit 20`

- `search-full`
  Invocation: `icu activities search-full <query> [--limit N]`
  Notes: returns full activity objects instead of search summaries. No `--fields` restriction — output includes wave-4's nine emit-only fields (see `list`, above) whenever the API returns them.
  Example: `icu activities search-full "group ride"`

- `interval-search`
  Invocation: `icu activities interval-search --minSecs N --maxSecs N --minIntensity N --maxIntensity N [--type auto|power|hr|pace] [--minReps N] [--maxReps N] [--limit N]`
  Notes: the implementation expects camelCase flag names, not the kebab-case spellings shown in help.
  Example: `icu activities interval-search --minSecs 180 --maxSecs 480 --minIntensity 90 --maxIntensity 120`

- `around`
  Invocation: `icu activities around <activity-id> [--limit N] [--route-id ID]`
  Notes: `--route-id` is converted to the API query `route_id`.
  Example: `icu activities around i123 --limit 10`

- `manual`
  Invocation: `icu activities manual --type Ride --name NAME --moving-time SECS [--distance M] [--training-load N] [--start-date DATE]`
  Notes: `--start-date` is supported even though it is omitted from help.
  Example: `icu activities manual --type Ride --name "Trainer Z2" --moving-time 5400 --distance 42000 --training-load 65`

## activity

Invoke these commands as `icu activity <id> <action>`.

- `show`
  Invocation: `icu activity <id> show [--intervals]`
  Notes: `--intervals` adds interval data to the response.
  Example: `icu activity i123 show`
  Example: `icu activity i123 show --intervals`

- `update`
  Invocation: `icu activity <id> update --name NAME [--description DESC] [--type Ride] [--training-load N]`
  Notes: `--training-load` writes the activity `icuTrainingLoad` value. Use a measured or API-provided HR-derived load when correcting activities with incomplete power data; the CLI does not invent HRSS/tTSS values.
  Example: `icu activity i123 update --name "Afternoon Ride" --description "Updated title"`

- `delete`
  Invocation: `icu activity <id> delete`
  Example: `icu activity i123 delete`

- `intervals`
  Invocation: `icu activity <id> intervals [--json]`
  Example: `icu activity i123 intervals --json`
  Calls `GET /api/v1/activity/{id}?intervals=true` (the activity plus its intervals in one call; `GET /api/v1/activity/{id}/intervals` returns the same DTO). Snake_case `icu_intervals`/`icu_groups` are decoded; `analyzed` is optional and not printed. Default output is a table (type, label, start, duration, avg/NP/max W, avg/max HR, decoupling, zone, load, group; a real 0 prints 0, a missing value `-`) plus one line per group; `--json` prints `{id, icuIntervals, icuGroups}` (empty arrays when there are none); the JSON fields use `omitempty`, so a real 0 `decoupling` or `zone` is omitted in `--json` (only the table distinguishes 0 from missing).

- `streams`
  Invocation: `icu activity <id> streams [--types watts,heartrate,cadence]`
  Example: `icu activity i123 streams --types watts,heartrate`

- `estimate-power`
  Invocation: `icu activity <id> estimate-power --bike-mass-kg N [--rider-mass-kg N] [--cda N | --calibrate-from-measured] [--crr N] [--drivetrain-eff N] [--air-density N] [--min-gap-seconds N] [--include-streams] [--file PATH] [--types CSV] [--ftp N] [--no-weather] [--refill-after-pm-death | --refill-after-cadence-death | --refill-from-index N]`
  Defaults: stream `--types watts,cadence,left_right_balance,altitude,distance,velocity_smooth,heartrate,time`; when omitted, `--crr` defaults to `0.0045` and `--drivetrain-eff` to `0.975` (both labeled in output warnings as explicit omissions, not silent coaching thresholds). Rider mass falls back to athlete `icuWeight`/`weight` when `--rider-mass-kg` is omitted.
  Notes: Read-only dry-run. Classifies each sample as `measured`, `true_zero`, or `missing`. Dual-sided PM edge cases use `left_right_balance`: L/R is present only while the meter is alive (first half with real watts+RPM+balance stays measured); a long null L/R tail after the last present sample is meter death. Cadence freewheels mid-ride are not death (end-anchored cadence null only). Prior accepted fills leave positive watts after death; pass `--refill-after-pm-death` (balance → cadence) to re-open only that second-half gap. Outdoor aero weather priority: activity fields → Open-Meteo archive → forecast past → historical-forecast. Per-sample headwind uses weather × track heading; density from pressure/temp when available. Calibration from the measured segment uses those per-sample series so wind is not absorbed into CdA as still air. Prefer `--calibrate-from-measured` on the alive segment. Does not mutate Intervals.icu. Does not update Strava or other platforms.
  Example: `icu activity i123 estimate-power --bike-mass-kg 9 --calibrate-from-measured --refill-after-pm-death --file fill.json`

- `estimate-power-accept`
  Invocation: `icu activity <id> estimate-power-accept --file PATH`
  Notes: Mutates the activity by `PUT`ing the filled `watts` stream from a prior `estimate-power --file` result. Requires matching `activityId` and non-empty `filledWatts`. Does not invent `icu_training_load`; server reanalysis owns load after the stream write. Supporter-only upstream. Back up streams and the dry-run fill file before accept for rollback (re-accept a prior watts payload). **Strava is not updated:** export `fit-file` after accept, delete the broken Strava activity, and re-upload; see notes under `fit-file` below.
  Example: `icu activity i123 estimate-power-accept --file fill.json`

- `estimate-power-backtest`
  Invocation: `icu activity <id> estimate-power-backtest --bike-mass-kg N [--rider-mass-kg N] [--crr N] [--drivetrain-eff N] [--calibrate-from-measured] [--mode mask_second_half|mask_after_fraction|mask_scatter] [--mask-fraction 0.5] [--no-weather]`
  Defaults: `--mode mask_second_half`, `--calibrate-from-measured` when `--cda` is omitted, `--mask-fraction 0.5` for `mask_after_fraction`, `0.35` for `mask_scatter`.
  Notes: Read-only replay for **outdoor** rides only (`VirtualRide`/Zwift/indoor rejected — not real free-air physics). Uses the same real-weather aero path as `estimate-power`. Prefer continuous measured PM (no prior fill accept) so held-out watts are real. Modes: `mask_second_half` / `mask_after_fraction` simulate mid-ride PM death; `mask_scatter` drops samples across the ride to score model fidelity when neighbors still exist. Scores include pearsonR, spearmanRho, bias, MAD residual z-scores, robustRmse (outlier-aware), zScorePearsonR. In-repo automated gates: physics-consistent synthetic mask → pearsonR/spearmanRho ≥ 0.95 and residualZMedianAbs ≤ 1.0; outdoor-shaped noisy fixture → pearsonR/spearmanRho ≥ 0.80, |bias| within absolute/relative bounds, residualZMedianAbs ≤ 1.5. Known planted headwind series must beat still-air. Live outdoor scores are corroboration only (draft/GPS noise); CFD is out of scope.
  Example: `icu activity i123 estimate-power-backtest --rider-mass-kg 81 --bike-mass-kg 7.8 --calibrate-from-measured`

- `power-vs-hr`
  Invocation: `icu activity <id> power-vs-hr`
  Example: `icu activity i123 power-vs-hr`

- `power-curve`
  Invocation: `icu activity <id> power-curve`
  Example: `icu activity i123 power-curve`

- `hr-curve`
  Invocation: `icu activity <id> hr-curve`
  Example: `icu activity i123 hr-curve`

- `pace-curve`
  Invocation: `icu activity <id> pace-curve`
  Example: `icu activity i123 pace-curve`

- `best-efforts`
  Invocation: `icu activity <id> best-efforts [--stream STREAM] [--duration N] [--distance N] [--count N]`
  Example: `icu activity i123 best-efforts --duration 300 --count 5`

- `map`
  Invocation: `icu activity <id> map [--bounds BOUNDS] [--weather]`
  Example: `icu activity i123 map --weather`

- `weather-summary`
  Invocation: `icu activity <id> weather-summary [--descr_config VALUE]`
  Notes: the supported flag name uses an underscore.
  Example: `icu activity i123 weather-summary`

- `weather`
  Invocation: `icu activity <id> weather`
  Notes: alias for `weather-summary`.
  Example: `icu activity i123 weather`

- `segments`
  Invocation: `icu activity <id> segments`
  Example: `icu activity i123 segments`

- `messages`
  Invocation: `icu activity <id> messages`
  Example: `icu activity i123 messages`

- `file`
  Invocation: `icu activity <id> file`
  Notes: Returns raw bytes for the **original** uploaded device/source file. Does **not** include Intervals stream edits (for example filled watts after `estimate-power-accept`).
  Example: `icu activity i123 file > activity.bin`

- `fit-file`
  Invocation: `icu activity <id> fit-file`
  Notes: Returns raw bytes for an Intervals-generated FIT that **includes processed streams** (power/HR fixes and other stream edits on the activity). Use this after `estimate-power-accept` when re-uploading to Strava or another platform: Strava does not receive Intervals stream `PUT`s, and the Strava API cannot rewrite watts on an existing activity. Typical workflow: accept fill on Intervals → download `fit-file` → delete the broken Strava activity → upload the FIT at https://www.strava.com/upload/select. Watch for duplicate re-imports into Intervals from Strava/Wahoo after re-upload.
  Example: `icu activity i123 fit-file > activity-filled.fit`

- `gpx-file`
  Invocation: `icu activity <id> gpx-file`
  Notes: returns raw bytes.
  Example: `icu activity i123 gpx-file > activity.gpx`

## analysis

- `coaching`
  Invocation: `icu analysis coaching [--history-oldest DATE --history-newest DATE] [--plan-oldest DATE --plan-newest DATE] [--history-days N] [--plan-days N] [--sport-type TYPE] [--calendar-id ID] [--resolve BOOL] [--activity-fields CSV] [--limit N] [--include-adaptation BOOL] [--include-private BOOL] [--adaptation-curves CSV] [--timezone TZ]`
  Athlete name, email, bio, city/state/country, date of birth and Strava id are omitted unless `--include-private` is set.
  Defaults: `--history-days 84`, `--plan-days 28`, `--sport-type Ride`, `--adaptation-curves r.OLDEST.NEWEST,r.<prior equal window>` when adaptation is requested
  Notes: Read-only JSON facade for coaching/report workflows. Fetches athlete, sport settings, history activities, wellness, plan-range events, NOTE events, and optional adaptation inputs, then bundles existing cycling, wellness, plan, and adaptation analyses into one payload. `scope.timezone` and `scope.timezoneSource` (`flag`, `athlete` or `default_utc`) report the timezone used, as in `analysis wellness`. `--activity-fields` is **deprecated and ignored** (D-8, wave-2): the activity fetch always uses its own fixed field list. Wellness-backed readiness prefers Zepp `HybridCharge`/`BioCharge` when Zepp auth is available and falls back to Intervals wellness `sleepScore` otherwise. Parsing is strict: unknown flags, positional arguments, missing values, malformed dates/integers, and invalid booleans fail before auth or HTTP. Booleans accept bare/`true`/`false`/`1`/`0`; explicit date pairs cannot be mixed with their day flags; day counts and `--limit` must be positive. `--limit` caps only history activities. Plan ranges are validated before and after ISO-week alignment. Empty calendar collections are `[]`; top-level warnings include stable, prefixed, exact-deduplicated analyzer warnings. `analyses.cycling` carries wave-2's `validity`/`load.byChannel` contract; see `docs/analysis.md`.
  Example: `icu analysis coaching --history-oldest 2026-04-06 --history-newest 2026-06-28 --plan-oldest 2026-06-29 --plan-newest 2026-07-26 --resolve`

- `cycling`
  Invocation: `icu analysis cycling [--oldest DATE --newest DATE | --days N] [--fields CSV] [--limit N] [--min-included-activities N]`
  Defaults: `--days 28`; `--min-included-activities` has no default (skipped when omitted or `0`)
  Notes: `--fields` is **deprecated and ignored** (D-8, wave-2): the activity fetch always uses its own fixed field list so `validity`/pairing/load fields can never be silently dropped by a caller-supplied override; the flag is accepted only for backward CLI compatibility. `--days` must be a positive integer; invalid values are errors. Explicit dates must use `YYYY-MM-DD`, be chronological, and cannot be combined with `--days`. Default date ranges are calculated in UTC; use explicit dates in the athlete's local timezone for daily-accurate boundaries. Output scope includes `timezone` and `timezoneSource`. Output now includes a `validity` block (D-3: per-flag `icu_ignore_power`/`icu_ignore_hr`/`icu_ignore_time` accounting, STRAVA-stub exclusion count) and `load.byChannel`/`load.divergence` (D-23 tri-load breakdown); see `docs/analysis.md` for the full contract, the D-4 structural-refusal warnings, and the ignore-flag inertness statement. `--min-included-activities` never blocks output by itself; it only adds a named warning when `validity.included` falls below it.
  Example: `icu analysis cycling --days 42`

- `wellness`
  Invocation: `icu analysis wellness [--oldest DATE --newest DATE | --days N] [--fields CSV]`
  Defaults: `--days 28`
  Notes: `--days` must be a positive integer; invalid values are errors. Explicit dates must use `YYYY-MM-DD`, be chronological, and cannot be combined with `--days`. Default date ranges are calculated in UTC; use explicit dates in the athlete's local timezone for daily-accurate boundaries. Output scope includes `timezone` and `timezoneSource`. HRV readiness uses a dynamic recent-vs-baseline comparison with robust z-score when enough samples exist; the raw latest/mean ratio is contextual only. The sleep/recovery signal prefers Zepp `HybridCharge`/`BioCharge` when Zepp auth is available and exposes the chosen source through `sleep.scoreName`, with `sleep.fallbackScoreName` and `warnings` when it had to fall back to `sleepScore`.
  Example: `icu analysis wellness --oldest 2026-04-20 --newest 2026-05-31`

- `plan`
  Invocation: `icu analysis plan [--history-oldest DATE --history-newest DATE] [--plan-oldest DATE --plan-newest DATE] [--history-days N] [--plan-days N] [--sport-type TYPE] [--calendar-id ID] [--resolve] [--activity-fields CSV]`
  Defaults: `--history-days 84`, `--plan-days 28`, `--sport-type Ride`
  Notes: `--activity-fields` is **deprecated and ignored** (D-8, wave-2): the activity fetch always uses its own fixed field list. Explicit history and plan ranges must be complete chronological `YYYY-MM-DD` pairs and cannot be combined with their corresponding day flags. `--history-days` and `--plan-days` must be positive integers; invalid values are errors. Plan dates are aligned to ISO week boundaries (Monday/Sunday) and the aligned range is revalidated so weekly planned loads are complete. Default date ranges are calculated in UTC; use explicit dates in the athlete's local timezone for daily-accurate boundaries. Output scope includes `timezone` and `timezoneSource`. The embedded wellness context uses the same Zepp `HybridCharge`/`BioCharge` preference and `sleepScore` fallback as `analysis wellness`.
  Example: `icu analysis plan --history-days 84 --plan-days 28 --resolve`

- `adaptation`
  Invocation: `icu analysis adaptation [--oldest DATE --newest DATE | --days N] [--type Ride] [--curves 42d,365d] [--filters FILTERS] [--newest DATE] [--limit N] [--activity-fields CSV]`
  Defaults: `--days 28`, `--type Ride`, `--curves r.OLDEST.NEWEST,r.<prior equal window>` (non-overlapping)
  Notes: `--activity-fields` is **deprecated and ignored** (D-8, wave-2): the activity fetch always uses its own fixed field list. `--newest` applies to the power-curve fetch; `--limit` applies to activity history fetch. `--days` must be a positive integer; invalid values are errors. Explicit dates must use `YYYY-MM-DD`, be chronological, and cannot be combined with `--days`. Default date ranges are calculated in UTC; use explicit dates in the athlete's local timezone for daily-accurate boundaries. Output scope includes `timezone` and `timezoneSource`. `scope.activities` here is not yet filtered against STRAVA stubs (see `docs/analysis.md` Current Limitations for `analysis adaptation`).
  Example: `icu analysis adaptation --days 42 --type Ride --curves 42d,365d`

- `microcycle`
  Invocation: `icu analysis microcycle [--date DATE | --week DATE | --from DATE --to DATE] [--json] [--full] [--no-plan] [--no-wellness] [--sport-type TYPE] [--timezone TZ]`
  Defaults: current Monday-Sunday microcycle, `--sport-type Ride`, timezone from `--timezone`, else the athlete profile timezone, else UTC; wellness is read only up to today.
  Notes: Experimental read-only diagnostic contract for LLM/skill consumers. Reads activities with a 90-day lookback, planned events, wellness, and sport settings. When wellness is enabled, the readiness sleep/recovery signal prefers Zepp `HybridCharge`/`BioCharge` and falls back to `sleepScore` when needed. JSON is the primary contract; human output is a brief inspection view.
  Example: `icu analysis microcycle --from 2026-06-08 --to 2026-06-14 --json`

- `micro`
  Invocation: `icu analysis micro [--date DATE | --week DATE | --from DATE --to DATE] [--json] [--full] [--no-plan] [--no-wellness] [--sport-type TYPE] [--timezone TZ]`
  Notes: Alias for `analysis microcycle`. This replaces the former experimental per-activity micro-analysis command.
  Example: `icu analysis micro --json`

- `workout`
  Invocation: `icu analysis workout <activity-id> [--event-id ID] [--calendar-id ID] [--sport-type TYPE] [--match-window-hours N] [--stream-types CSV]`
  Defaults: `--match-window-hours 24`, `--stream-types watts,heartrate,cadence`, `--sport-type` inferred from the activity type and falling back to `Ride`.
  Notes: Read-only JSON contract for planned-workout execution review. The command fetches the activity, detected intervals, raw streams, sport settings, and either the explicit `--event-id` or nearby resolved calendar events. It emits match confidence, planned workout steps, execution micro metrics, session/rep/step comparison, and warnings when plan, stream, interval, FTP, or LTHR data is missing. `match.source` (D-21) names how the pairing was chosen — `server_paired_event_id`, `heuristic`, `not_a_record` (D-24 STRAVA stub, no pairing attempted), or `unmatched` — and `match.compliance` is emitted only alongside a real pairing (`nil`/absent otherwise, never a fabricated `0`); see `docs/analysis.md`.
  Example: `icu analysis workout i123 --calendar-id 1`

## plan

- `show`
  Invocation: `icu plan show --file PATH --intent-file PATH [--allow-today] [--allow-past] [--now-date DATE] [--type SPORT] [--session-environment indoor|outdoor]`
  Notes: Dry-run command. Reads an explicit multi-session intent JSON (`icu.plan.intent.v1`), fetches activities/events for the intent range and sport settings for `--type`, else `constraints.defaultType`, else the first typed session (so `ftp` and `indoor_ftp` are always read when a session has a type), builds an editable `icu.plan.v2` proposal, and writes pretty JSON to `--file` (mode `0600`). Does not mutate Intervals.icu. Sessions are matched to existing events by `uid` or by date+name. `desc` is written to the event body; `descLocal` (else `desc`) is used for local planned-load calculation. Cancel defaults off; weekly targets warn unless `strictTargets` is true. No embedded session library or coach heuristics. `--session-environment` overrides the intent file's own `constraints.sessionEnvironment` and decides which FTP number a session with no per-record signal is priced at; it is distinct from `--indoor` on `events create`/`ftp update` and `--indoor-ftp` on `sports update`, which set a record's own stored value rather than deciding pricing for this run. See `docs/plan.md`.
  Example: `icu plan show --file plan.json --intent-file intent.json --now-date 2026-07-27 --type Ride`

- `preview`
  Invocation: `icu plan preview --file PATH [--no-live-check] [--max-ramp CTL/WEEK] [--now-date DATE] [--timezone TZ] [--save-learned]`
  Notes: Validates the proposal and prints a non-mutating calendar operation preview (pending create/update/cancel counts, expected load, and `validation` blocking/errors/warnings). Each operation includes `description` as it will render, one array entry per line; a description with literal `\n`/`\r`/`\t` escapes is a blocking validation error (also in `plan show`). Exits non-zero when validation is blocking. Live-checks source hashes and baseline drift only when non-blocking, unless `--no-live-check` is set. The live check also adds `projection`: CTL/ATL/TSB projected day by day with Intervals.icu's EWMA (`x += k·(load − x)`, `k = 1 − exp(−1/τ)`, τ = 42/7 days unless the profile sets `ctlDays`/`atlDays`) from the last wellness row before today (never the last activity) through the proposal end date. CTL and ATL get separate loads, as in Intervals.icu: past days use wellness `ctlLoad`/`atlLoad`; activity types that count toward ATL only (e.g. WeightTraining, Workout) are left out of planned CTL load. A type's class is learned per day from the subset of activity loads that sums exactly to that day's `ctlLoad`, used in memory (with `--save-learned`, also saved atomically in the local profile as `learnedFitnessLoadTypes`; a type later seen both ways drops its saved class; without the flag the preview writes nothing), and overridden by `profile set --fitness-load-types TYPE=ctl|atl-only`; a type with no or conflicting evidence is assumed to count toward CTL and warned. "Today" is `--now-date`, else today in `--timezone` / the athlete timezone. Today uses completed load plus planned sessions not paired with a completed activity; later days use existing calendar workouts not replaced by an operation plus pending create/update loads. `projection.weeks[].rampPerWeek` is the largest rolling 7-day CTL change ending in that week, seeded with real wellness CTL (no extrapolation of partial weeks); `rampKnown` is false when fewer than 7 prior days are known. A known ramp above `--max-ramp` (else the profile's `maxRampPerWeek`) is flagged `overCap` and warned. With no cap configured the ramp is reported but never flagged. All reads are GETs. Unknown flags are rejected.
  Example: `icu plan preview --file plan.json --max-ramp 5`

- `accept`
  Invocation: `icu plan accept --file PATH`
  Notes: Re-validates the proposal (including stored blocking errors and `strictTargets` weekly misses) and hard-fails before any API call when blocking. Then rejects baseline drift, applies pending `create`/`update`/`cancel` operations (each update/cancel first saves a local backup of the event; its path is in the result's `backupPath`, and a failed backup fails that operation without touching the event), writes apply results back to the same file, and prints the apply summary. After each update the post-write hash is saved in its backup; if that fails, the result carries a `warning` (also on stderr) and the event's next `events update`/`revert` needs `--force`. Unknown flags are rejected.
  Example: `icu plan accept --file plan.json`

## profile

Local training profile stored in the config file under `profile`. Nothing here is sent to Intervals.icu. Every field is optional; an unset field disables its check instead of falling back to a built-in number.

- `show`
  Invocation: `icu profile show`
  Notes: Prints the profile JSON (`{}` when none is configured).

- `set`
  Invocation: `icu profile set [--target-ftp W] [--outdoor-ftp W] [--indoor-ftp W] [--max-ramp CTL/WEEK] [--min-z2-minutes N] [--z2-low PCT --z2-high PCT] [--usual-days mon,wed,...] [--usual-times HH:MM,...] [--max-similar-sessions N] [--ctl-days N] [--atl-days N] [--thresholds JSON|-] [--fitness-load-types TYPE=ctl|atl-only,...|-]`
  Notes: Merges the given fields into the stored profile; `-` clears a field. Days are `sun`..`sat`. The Z2 band defaults to the sport settings' power zones (Z2 = zone 1 upper bound, zone 2 upper bound] when `--z2-low/--z2-high` are not set.
  Example: `icu profile set --target-ftp 280 --indoor-ftp 250 --max-ramp 5 --usual-days tue,thu,sat --usual-times 07:00`

  `plan show` and `plan preview` add `profile:` warnings for sessions on unusual days or start times, an intent `ftp` above `targetFtp`, and weeks whose planned Z2 minutes are below `minZ2MinutesPerWeek`. `plan preview` has no sport settings offline, so it only knows the Z2 band from the profile.

  Readiness thresholds (B7): no fixed readiness numbers are built in. Each WATCH/RED bound is derived from the athlete's own history in the analysis window: baseline = median of the earlier samples, scale = MAD × 1.4826 (standard deviation if the MAD is 0), WATCH at `watchZ` (default 1.5) and RED at `redZ` (default 2.5) robust z in the bad direction, and no level at all (`""`, lactate `insufficient_history`, forecast `no_baseline`, power-curve deltas `insufficient_history`) with fewer than `minSamples` (default 14) baseline samples. Applies to HRV (7-day recent mean vs earlier days, low is bad), resting HR (latest, high is bad), sleep/recovery score (latest, low), lactate (latest, high), TSB from wellness (today, low; also the plan forecast's lowest TSB), plan durability (newest week's mean decoupling vs earlier rides, high) and power-curve adaptation (±`watchZ` × the robust spread of the athlete's own deltas across durations, needs ≥ 3 durations). Each signal reports its `level` and `threshold` (`watch`, `red`, `baseline`, `scale`, `samples`, `source`). `--thresholds` stores overrides as JSON: `watchZ`, `redZ`, `minSamples` tune the method; `hrvWatch`/`hrvRed`, `restingHrWatch`/`restingHrRed`, `sleepWatch`/`sleepRed`, `lactateWatch`/`lactateHigh`, `tsbWatch`/`tsbRed`, `decouplingWatchPct`, `adaptationChangePct` pin absolute bounds (source `profile`). Example: `icu profile set --thresholds '{"watchZ":2,"sleepWatch":72}'`; `--thresholds -` clears them. Baselines use the 42 days ending 7 days before the newest sample; wellness reads always fetch that history even with a short `--oldest`. With no signal judgeable the aggregate `state` is `INSUFFICIENT` (confidence `low`) plus a warning.
  FTP per session: `plan show` and `rebalance` read outdoor and indoor FTP (`GET /athlete/{id}/sport-settings/{type}`) from the Intervals.icu sport settings (`ftp`, `indoor_ftp`). When Intervals.icu has no number, the profile's `outdoorFtp`/`indoorFtp` fills the gap (an `ftp:` warning says so); a non-zero Intervals.icu value always wins, with a warning if the profile disagrees. Each session is then priced at indoor FTP when its type is indoor (e.g. `VirtualRide`) or its intent draft sets `"indoor": true`, otherwise at outdoor FTP; `--session-environment` still overrides ambiguous sessions.

  Both commands also run a monotony check (with or without a profile): a `monotony:` warning lists weeks where more than `maxSimilarSessionsPerWeek` (default 2, so the third session with the same structure in a week warns) non-cancelled sessions share the same structure. Structure is the parsed step sequence (durations, %FTP targets, repeats), so indentation and spacing do not matter; unsupported descriptions are compared as normalised text, and sessions without a description are ignored.

## rebalance

- `show`
  Invocation: `icu rebalance show --file PATH --oldest DATE --newest DATE [--target-load N] [--target-tolerance N] [--now-date DATE] [--type SPORT] [--target POWER] [--start-time HH:MM] [--min-session-minutes N] [--max-session-minutes N] [--duration-step-minutes N] [--allocation-basis explicit_equal] [--allow-today] [--allow-past] [--wellness-lookback-days N] [--max-intensity IF] [--max-watts WATTS] [--z1-if IF] [--z2-if IF] [--note TEXT] [--level X] [--mode MODE] [--week LABEL] [--strategy NAME] [--session-environment indoor|outdoor] [--activity-fields CSV] [--limit N]`
  Notes: Dry-run command. It fetches completed activities, calendar events, sport settings only when `--type` is explicitly provided, and wellness context, then writes a pretty JSON proposal to `--file`. It does not mutate Intervals.icu. Wellness-backed readiness prefers Zepp `HybridCharge`/`BioCharge` when Zepp auth is available and falls back to `sleepScore` otherwise. The proposal includes baseline load, dynamic targets, selected operations, validation, source hashes for update/cancel operations, and per-session decision sources for sport type, target type, time, allocation, intensity, duration, and classification. Each session also carries its own resolved `ftpApplied`/`ftpSource`/`confidence` (D-10c; see `docs/rebalance.md`). `--max-intensity` and `--max-watts` cap generated POWER workout intensity; `--max-hr` is rejected because rebalance does not generate HR-target sessions, and `--target` must be `POWER` when provided. Rebalance does not use hidden fallback IF, sport type, target type, tolerance, duration, time, or allocation defaults; missing sport settings/history must be supplied through explicit flags or the proposal is blocking. `--wellness-lookback-days` defaults to `42` as the analysis window used to fetch wellness context. `--session-environment` decides which FTP number a session with no per-record signal is priced at, and is rejected outright when the week already mixes indoor/outdoor sessions by type; it is distinct from `--indoor` on `events create`/`ftp update` and `--indoor-ftp` on `sports update`, which set a record's own stored value rather than deciding pricing for this run. `--max-session-minutes` caps generated session duration alongside `--min-session-minutes`. `--z1-if`/`--z2-if` set explicit Z1/Z2 intensity factors instead of deriving them from history. `--note` attaches a free-text note to the proposal. `--level`, `--mode`, `--week`, and `--strategy` select and parameterize the `adaptive-bidirectional` strategy (see `docs/rebalance.md`); the default strategy is `target-preserving-z2`. `--activity-fields` is deprecated and ignored (D-8): the activity fetch always uses its own fixed field list. `--limit` bounds the activity fetch page size.
  Example: `icu rebalance show --file rebalance.json --oldest 2026-06-22 --newest 2026-06-28 --type Ride --target POWER --target-load 354 --target-tolerance 10 --start-time 07:00 --min-session-minutes 20 --duration-step-minutes 5 --allocation-basis explicit_equal`

- `preview`
  Invocation: `icu rebalance preview --file PATH [--no-live-check]`
  Notes: Validates the proposal and prints a non-mutating calendar operation preview including `validation` blocking/errors/warnings. Exits non-zero when blocking. Live-checks source hashes and baseline drift only when non-blocking, unless `--no-live-check` is set. Unknown flags are rejected. Does not mutate Intervals.icu.
  Example: `icu rebalance preview --file rebalance.json`

- `accept`
  Invocation: `icu rebalance accept --file PATH`
  Notes: Reads the edited proposal, re-validates schema/operations/stored blocking errors and hard-fails before any API call when blocking, verifies source hashes for update/cancel operations, applies pending `create`, `update`, and `cancel` operations, writes apply results back to the same file, and prints the apply summary. Unknown flags are rejected.
  Example: `icu rebalance accept --file rebalance.json`

- `approve`
  Invocation: `icu rebalance approve --file PATH --reason TEXT [--target-load N] [--level X] [--mode MODE]`
  Notes: Binds an outside-envelope proposal to an explicit rationale and explicit limits. Explicit approval limits are stored under `approve` so the original proposal constraints and evaluations remain unchanged; `accept` recomputes the approval fingerprint and rejects drifted proposals.
  Example: `icu rebalance approve --file rebalance.json --reason "coach override" --target-load 380 --level 0.7`

## athlete

- `show`
  Invocation: `icu athlete show [--include-private]`
  Date of birth and Strava id are omitted unless `--include-private` is set.
  Example: `icu athlete show`

- `update`
  Invocation: `icu athlete update [--weight KG] [--icu-weight KG] [--height METERS] [--name NAME] [--bio TEXT] [--dry-run]`
  Reads current values first; `--dry-run` previews the snake_case body without writing. After a write it reads the athlete back and exits non-zero on a mismatch.
  Notes: fields are optional partial updates.
  Example: `icu athlete update --weight 81.2 --height 1.81`

- `profile`
  Invocation: `icu athlete profile`
  Example: `icu athlete profile`
  Note: the output is not redacted (there is no `--include-private` here): `athlete` carries your id, name, city, state, country, timezone, sex and bio (and `icuCoach` when set), plus any `customItems` and `sharedFolders`.

- `summary`
  Invocation: `icu athlete summary [--start DATE] [--end DATE]`
  Example: `icu athlete summary --start 2026-05-01 --end 2026-05-31`

- `plan`
  Invocation: `icu athlete plan` or `icu athlete plan --plan-id ID [--start-date DATE]`
  Notes: help shows an optional `update` token, but the implementation switches modes based on `--plan-id`.
  Example: `icu athlete plan --plan-id 7 --start-date 2026-06-01`

- `settings`
  Invocation: `icu athlete settings [--device desktop|phone|tablet]`
  Defaults: `desktop`
  Example: `icu athlete settings --device phone`

## chats

- `list`
  Invocation: `icu chats list`
  Example: `icu chats list`

- `get`
  Invocation: `icu chats get <id>`
  Example: `icu chats get 42`

- `messages`
  Invocation: `icu chats messages <id> [--limit N]`
  Example: `icu chats messages 42 --limit 100`

- `send`
  Invocation: `icu chats send --content MSG [--to ATHLETE_ID]`
  Example: `icu chats send --content "See you at 6am" --to i445643`

## config

- `show`
  Invocation: `icu config show`
  Notes: prints config path and non-secret values. API key and Zepp login token show only a 12-character SHA256 fingerprint and length, never partial or raw secret characters.
  Example: `icu config show`

- `set`
  Invocation: `icu config set [--api-key KEY] [--athlete-id ID] [--output json|csv|table] [--zepp-login-token TOKEN]`
  Notes: current code supports partial updates even though help text foregrounds `--api-key`.
  Example: `icu config set --api-key secret --athlete-id 0`

- `path`
  Invocation: `icu config path`
  Example: `icu config path`

- `diagnose`
  Invocation: `icu config diagnose [--verbose]`
  Notes: does not require auth.
  Example: `icu config diagnose --verbose`

## curves

- `power`
  Invocation: `icu curves power [--type Ride] [--curves 1y|42d|s0] [--newest DATE] [--filters FILTERS]`
  Defaults: `Ride`
  Example: `icu curves power --type Ride --curves 42d,365d`

- `hr`
  Invocation: `icu curves hr [--type Ride] [--curves CURVES]`
  Defaults: `Ride`
  Example: `icu curves hr --type Ride`

- `pace`
  Invocation: `icu curves pace [--type Run] [--curves CURVES]`
  Defaults: `Run`
  Example: `icu curves pace --type Run`

- `power-hr`
  Invocation: `icu curves power-hr --start DATE --end DATE`
  Example: `icu curves power-hr --start 2026-05-01 --end 2026-05-31`

- `mmp`
  Invocation: `icu curves mmp [--type Ride]`
  Defaults: `Ride`
  Example: `icu curves mmp --type Ride`

## custom

- `list`
  Invocation: `icu custom list`
  Example: `icu custom list`

- `get`
  Invocation: `icu custom get <id>`
  Example: `icu custom get 1`

- `create`
  Invocation: `icu custom create --name NAME --type TYPE`
  Example: `icu custom create --name "Readiness" --type FITNESS_CHART`

- `update`
  Invocation: `icu custom update <id> [--name NAME] [--type TYPE]`
  Example: `icu custom update 1 --name "Readiness v2"`

- `delete`
  Invocation: `icu custom delete <id>`
  Example: `icu custom delete 1`

## events

- `list`
  Invocation: `icu events list --oldest DATE --newest DATE [--category WORKOUT] [--ext zwo|mrc|erg|fit] [--limit N] [--calendar_id ID] [--resolve]`
  Notes: `--calendar_id` uses an underscore and is omitted from help text.
  Example: `icu events list --oldest 2026-06-01 --newest 2026-06-28 --category WORKOUT --resolve`

- `get`
  Invocation: `icu events get <id>`
  Example: `icu events get 123`

- `create`
  Invocation: `icu events create [--category WORKOUT] [--type Ride] --name NAME --start-date DATE [--moving-time SECS] [--training-load N] [--desc DESC | --desc-file PATH] [--calculate-load --ftp N] [--color VALUE] [--indoor] [--external-id ID] [--uid UID --upsert]`
  Defaults: `--category WORKOUT`, `--type Ride`
  Notes: `NOTE` events behave like all-day calendar notes in Intervals.icu; the date is preserved, but the time-of-day portion of `--start-date` may be normalized away. Long `NOTE` descriptions can also fail upstream with HTTP 500, so prefer shorter notes or split large guidance across multiple notes. With `--calculate-load`, the CLI parses `--desc`, calculates `moving_time` and `icu_training_load` locally from power targets, sends those fields, and returns `{event, estimate, warnings}` so server values can be compared against the local estimate. `--calculate-load` prices power steps against FTP and is rejected for non-cycling types (`WeightTraining`, `Run`, `Workout`, …); for those set `--type` and pass `--moving-time`/`--training-load` directly. `--desc-file PATH` reads the description verbatim (real line breaks kept, trailing newline trimmed), must not be empty, and cannot be combined with `--desc`. `--upsert` requires `--uid`: Intervals.icu's `upsertOnUid` updates the event with the same `uid` (`external_id` is not used); that event is backed up locally before the POST (the uid search spans ten years either side of the date). If the POST updates an existing event that was not backed up (an id not newer than every id the search saw), the command fails loudly. Any description containing literal `\n`, `\r` or `\t` escape sequences is rejected before any request, because Intervals.icu would store them as text.
  Example: `icu events create --type WeightTraining --name "Strength A" --start-date 2026-06-03 --moving-time 2700 --training-load 30 --desc-file strength.txt`
  Example: `icu events create --name "Threshold" --start-date 2026-06-03 --training-load 90 --indoor`
  Example: `icu events create --name "Endurance" --start-date 2026-06-03 --desc "- 60m 70%" --calculate-load --ftp 300`

- `update`
  Invocation: `icu events update <id> [--name NAME] [--type TYPE] [--desc DESC | --desc-file PATH] [--training-load N] [--moving-time SECS] [--calculate-load --ftp N] [--force] [--dry-run]`
  Notes: `--calculate-load` is explicit only; descriptions are not parsed unless the flag is present. When enabled, calculated `moving_time` and `icu_training_load` override manual values for the request body. FTP pricing applies only to cycling types: `--type`, else the stored event type read by the backup GET. `--desc-file` and the literal-escape check behave as on `create`. Step targets accepted by `--calculate-load` (create and update; power only): `70%`; ranges `65-75%` and `110-130w`, priced at their midpoint; ramps only with the `ramp` keyword (`ramp 55-75%`, `ramp 100-200w`); watts `200w`; power zones `Zn`. Zones come from the event type's sport-settings `power_zones` (%FTP upper bounds, the last open-ended): Zn is the midpoint of its band, previous bound + 1 .. bound, as intervals.icu does (default Z2 = (56+75)/2 = 65.5%); each price stays inside its band (client decision): Z1 is min(50%, bound - 0.5) (bound 50: 49.5%, bound 60: 50%); an open-ended top zone (999) is 160% when the previous bound is below 160, else previous bound + 10; a finite top zone gets its normal midpoint. A zone the settings do not define is an error, and sport-settings are read only when a step uses a zone. Fallback (client decision): only when no zones are configured (sport-settings 404, or `power_zones` missing or empty), the intervals.icu default bands 55/75/90/105/120/150/999 are used (50/65.5/83/98/113/135.5/160%), with a `note:` on stderr and `powerZones` (`source: "default-fallback"`, `note`) in the JSON output and in the `--dry-run` JSON; with settings, `powerZones.source` is `sport-settings`. Any other sport-settings failure (401/403, 5xx, network) is an error and nothing is written. Rejected before any write, with the line number and the supported forms: HR, LTHR or Pace before or after a target (`- 10m HR 70%`, `- 30m Z2 HR`, `- 30m 70% HR`; other free text such as `heart rate` is a label and the step is priced as power), zone ranges (`Z3-Z4`), `ramp Z2` or a ramp without a range, targets of 0 or less, and typos above 1000% FTP or 3000 W. Above 300% FTP (watts against `--ftp`) the step is priced with a `warning:` on stderr naming the line, also in `warnings` in the JSON (the same key in the `--dry-run` JSON and in `workouts calculate`). Zone bounds must be above 0 and strictly increasing (a repeated 999 is rejected too: no fixture or mock response repeats it); invalid sport-settings bounds are an error and nothing is written. Zones are read with `GET sport-settings/{type}` for the requested type as given (`--type`, else the stored type), with no client-side mapping of e.g. VirtualRide to Ride; per the OpenAPI spec the API resolves a type to the sport settings that list it. The mock serves by path only, so VirtualRide (no fixture of its own) is a 404 there, and the fallback note names the requested type. A bare range is priced at its midpoint, so it loads less than the old ramp reading (FTP 266, `- 20m 40-100%`: 16, was 19). Cadence hints (`85rpm`, `cadence 90`) are not part of the step label.
  Example: `icu events update 123 --name "Threshold 4x8" --training-load 92`
  Example: `icu events update 123 --desc "- 60m 70%" --calculate-load --ftp 300`

  Backup: before the PUT, the current event is fetched and saved to the local backup directory (`$ICU_BACKUP_DIR`, else `backups/events/` next to the config file). If the backup fails, the update is not sent. After the PUT the backup records `postWriteHash` (and `postWriteAt`) of the event returned. Before the next update or revert, the current event is compared with the newest backup's `postWriteHash`: if it changed outside this CLI the command aborts with no PUT and no new backup, unless `--force`. A newest backup without `postWriteHash` (written by an older version) is also refused until `--force`. Delete/cancel backups are not compared. The hash (`icu.EventBackupHash`) covers every user-editable field (name, type, category, start/end, description, load, moving time, distance, workout doc, indoor, color, target, tags, uid, external id, targets, availability). Workout-doc fields Intervals.icu computes from FTP/LTHR/zones (top-level `ftp`, `average_watts`, `normalized_power`, `zoneTimes`, `strain_score`, `duration`, … and `_`-prefixed keys like a step's `_power`) are not hashed, so an FTP change alone is not an edit; a computed field not on that list makes the check report a change (safe side, use `--force`). Empty `tags` equal missing `tags`. The GET → compare → PUT sequence is not atomic: an edit made in Intervals.icu between the GET and the PUT is overwritten, though the pre-write backup still holds the state that was compared.

- `backups`
  Invocation: `icu events backups [--id ID]`
  Notes: Lists local event backups newest first (`path`, `eventId`, `reason`, `takenAt`). Local only.

- `revert`
  Invocation: `icu events revert (--backup PATH | --id ID) [--recreate] [--force] [--dry-run]`
  Notes: Restores an event from a backup (`--id` uses its newest backup that is not a pre-revert snapshot, so reverting twice does not undo the first revert). One GET serves both the pre-revert backup and the check: if the event already matches the backup, or it was edited outside this CLI since the newest backup's `postWriteHash` (or that backup predates the hash), the command aborts unless `--force`; the revert records `postWriteHash` in its pre-revert snapshot. By default it backs up the event's current state, then PUTs the backed-up JSON (every field, including ones the CLI does not model). Backups taken for a cancel or `events delete`, or `--recreate`, POST the event again without its old id: **reverting a cancel recreates the event under a new id** (Intervals.icu cannot restore a deleted id), so any external reference to the old id (plan files, trainer-platform sync, notes) must be updated to the new `id` printed by the command. A recreate records `restoredEventId` in the backup file and is refused when it was already done, or when an event with the same uid (or the same name, category, type and start time) exists on that date, unless `--force`. `--dry-run` prints what would happen without calling the API.
  Example: `icu events revert --id 12345 --dry-run`

- `delete`
  Invocation: `icu events delete <id> [--dry-run]`
  Notes: Backs the event up locally first (aborts if the backup fails), then DELETEs it and prints `{deleted, backupPath}`. Undo with `icu events revert --id ID` (recreated under a new id).
  Example: `icu events delete 123`

- `download`
  Invocation: `icu events download <id> [--ext zwo|mrc|erg|fit]`
  Defaults: `zwo`
  Notes: help text presents `--ext` as required, but the implementation defaults it to `zwo`.
  Example: `icu events download 123 --ext zwo > workout.zwo`

- `tags`
  Invocation: `icu events tags`
  Example: `icu events tags`

## fitness-events

- `list`
  Invocation: `icu fitness-events list`
  Example: `icu fitness-events list`

## folders

- `list`
  Invocation: `icu folders list`
  Example: `icu folders list`

- `create`
  Invocation: `icu folders create --name NAME [--type folder|PLAN] [--desc DESC]`
  Defaults: `folder`
  Example: `icu folders create --name "Base 2026" --type PLAN`

- `update`
  Invocation: `icu folders update <id> [--name NAME] [--desc DESC]`
  Example: `icu folders update 12 --name "Base 2026 A"`

- `delete`
  Invocation: `icu folders delete <id>`
  Example: `icu folders delete 12`

## ftp

- `show`
  Invocation: `icu ftp show [--sport Ride]`
  Defaults: `Ride`
  Example: `icu ftp show --sport Ride`

- `update`
  Invocation: `icu ftp update --value WATTS [--sport Ride] [--indoor] [--dry-run]`
  If the value already matches, nothing is written ("no changes").
  Defaults: `Ride`
  Notes: Sends `ftp` (or `indoor_ftp` with `--indoor`). Output shows `before`/`after`, the exact `body`, and a GET `readBack`; a read-back mismatch exits non-zero. `--dry-run` reads current settings and previews without writing.
  Example: `icu ftp update --value 285 --sport Ride`

## gear

- `list`
  Invocation: `icu gear list`
  Example: `icu gear list`

- `create`
  Invocation: `icu gear create --name NAME [--type Bike] [--distance M]`
  Defaults: `Bike`
  Example: `icu gear create --name "A bike" --distance 1200`

- `update`
  Invocation: `icu gear update <id> [--name NAME] [--distance M]`
  Example: `icu gear update 9 --distance 1800`

- `delete`
  Invocation: `icu gear delete <id>`
  Example: `icu gear delete 9`

## routes

- `list`
  Invocation: `icu routes list`
  Example: `icu routes list`

- `get`
  Invocation: `icu routes get <id> [--include-path]`
  Example: `icu routes get 321 --include-path`

## shared-event

- `get`
  Invocation: `icu shared-event get <id>`
  Notes: id-first parsing is also available, for example `icu shared-event 123 get`.
  Example: `icu shared-event get 123`

## sports

- `list`
  Invocation: `icu sports list`
  Example: `icu sports list`

- `get`
  Invocation: `icu sports get <type|id>`
  Example: `icu sports get Ride`

- `update`
  Invocation: `icu sports update <type|id> [--ftp WATTS] [--indoor-ftp WATTS] [--lthr BPM] [--max-hr BPM] [--hr-zones B1,B2,...] [--power-zones P1,P2,...] [--dry-run]`
  Notes: Any subset of fields; none is required. Reads current settings and sends only fields that differ, using the API's snake_case wire names (`ftp`, `indoor_ftp`, `lthr`, `max_hr`, `hr_zones`, `power_zones`, query `recalcHrZones=false`). Writes by default; output shows the before/after `changes`, the exact `body`, and a GET `readBack`. A read-back mismatch is reported in `message` and exits non-zero. `--dry-run` only previews. `--hr-zones` are zone upper bounds in bpm, each at most the effective max HR (the `--max-hr` given in the same command, else the current one); `--power-zones` are zone upper bounds in % of FTP (999 = open top zone). Zones must be strictly ascending positive integers, with the same count as the current zones (or the configured zone names when no zones are set).
  Example: `icu sports update Ride --hr-zones 121,148,166,177,182,187,198 --dry-run`

- `delete`
  Invocation: `icu sports delete <id>`
  Example: `icu sports delete 7`

## tags

- `activities`
  Invocation: `icu tags activities`
  Example: `icu tags activities`

- `events`
  Invocation: `icu tags events`
  Example: `icu tags events`

- `workouts`
  Invocation: `icu tags workouts`
  Example: `icu tags workouts`

## weather

- `config`
  Invocation: `icu weather config` or `icu weather config update [--id ID] [--lat LAT --lon LON] [--label NAME] [--location NAME] [--provider NAME] [--enabled true|false]`
  Notes: update mode is triggered by any of `--id`, `--lat`, `--lon`, `--label`, `--location`, `--provider`, or `--enabled`. The full forecast list is fetched first; only the selected entry is changed and every other location is sent back unchanged. The entry is chosen by `--id`, or is the only entry when exactly one exists (with several entries `--id` is required). An empty config or an `--id` that does not exist creates a new entry, which requires `--lat` and `--lon` and defaults to `--provider OPEN_WEATHER` and `--enabled true`. Coordinates must be numeric within ±90/±180. The command fails if the update response contains no forecasts.
  Example: `icu weather config --lat -34.60 --lon -58.38 --label "Buenos Aires" --enabled true`
  Example: `icu weather config --enabled false`
  Example: `icu weather config --id 1 --label Work`

- `forecast`
  Invocation: `icu weather forecast`
  Notes: Returns each configured location (`id`, `provider`, `label`, `location`, `lat`, `lon`) with the provider's `daily` (about 14 days) and `hourly` (about 40 rows) forecast arrays passed through verbatim, plus `error` when the provider reported one. These arrays are not in the OpenAPI snapshot.
  Example: `icu weather forecast`

## wellness

- `list`
  Invocation: `icu wellness list --oldest DATE --newest DATE [--fields f1,f2]`
  Example: `icu wellness list --oldest 2026-05-01 --newest 2026-05-31`

- `get`
  Invocation: `icu wellness get <date>`
  Example: `icu wellness get 2026-05-31`

- `update`
  Invocation: `icu wellness update <date> [--weight KG] [--resting-hr BPM] [--hrv VALUE] [--sleep-secs N] [--sleep-score VALUE] [--locked]`
  Notes: `--sleep-score` is supported even though it is omitted from help text.
  Example: `icu wellness update 2026-05-31 --resting-hr 49 --hrv 74.2 --sleep-score 83`

- `bulk`
  Invocation: `icu wellness bulk --file FILE.json`
  Example: `icu wellness bulk --file wellness.json`

- `upload`
  Invocation: `icu wellness upload <file.csv>`
  Example: `icu wellness upload wellness.csv`

- `sync`
  Invocation: `icu wellness sync [--oldest DATE] [--newest DATE] [--fields restingHR,hrv,sleepSecs,sleepScore] [--apply] [--overwrite] [--lock] [--timezone TZ] [--zepp-base-url URL] [--allow-insecure-zepp-host] [--json]`
  Notes: Reads Zepp (needs `icu zepp login`) and prints a diff; nothing is written without `--apply`. Default range: the last 7 days in the athlete timezone. Without `--overwrite` only empty intervals.icu fields are filled (`fill`); differing values are reported as `keep`. Day mapping: resting HR and sleep use Zepp's local day (the night ending that morning); an HRV reading goes on its local calendar day in the athlete timezone, and readings from 18:00 local count for the next day. Exit code is non-zero only if the band data (resting HR, sleep) or readiness sleepHRV fetch failed (the other source is still synced); a failed `HRVRMSSD` fetch is not a failure: it prints one `note: zepp hrv: HRVRMSSD samples failed (...)` line to stderr (JSON: one entry in the top-level `notes` array, `[]` otherwise) and only drops the dry-run `info:` lines. The top-level `notes` array (run-level messages, printed to stderr as `note:`) is not the per-row `note` field of `changes` (e.g. `suspected-partial-sync`). `--zepp-base-url` must be loopback or under zepp.com/huami.com (it receives the app token) unless `--allow-insecure-zepp-host`. If intervals.icu's own Zepp sync lags, a manual alternative is in the intervals.icu web app: **Settings > Zepp > Download old data > Wellness** for the affected range. That is a web-only action; this CLI does not automate it. Suspected partial sleep sync: when intervals.icu has `sleepSecs` > 0 but strictly below half of Zepp's (e.g. about 1.6 h against a full night), the row is marked `partial sync?` (JSON: `note: suspected-partial-sync` and an entry in `partialSleep` with the suggested command); fill-only mode still reports `keep`. Fix it with `--oldest DAY --newest DAY --overwrite --fields sleepSecs,sleepScore --apply`. sleepScore is overwritten too on purpose (a partial sync also undercounts it). The suggestion keeps the run's `--base-url`, `--zepp-base-url`, `--allow-insecure-zepp-host`, `--timezone` and `--athlete-id` (no secrets: credentials, query and fragment are removed from the URLs, with a warning) and is omitted when the run already used `--overwrite` or when a `--base-url`/`--zepp-base-url` does not parse (dropping it would point the command at the real API). Credentials placed in the URL *path* are not detected or redacted; do not put secrets in a base-URL path. HRV source: Zepp nightly HRV (readiness `sleepHRV`) per local day only. Days without it get no HRV written (with or without `--overwrite`); the dry run prints the mean of that night's `HRVRMSSD` samples as an `info:` line (JSON: `hrvSamplesInfo`), never written. 0, negatives and the 255 sentinel are never readings.
  Example: `icu wellness sync --oldest 2026-05-01 --newest 2026-05-07`

## zepp

Zepp (Amazfit) read-only access to wellness data not exposed by Intervals.icu.
Auth uses email/password against the same `api-mifit.huami.com` host the official
Zepp mobile app uses, and then exchanges the result for a per-request
`appToken`. The `country_code` returned by the auth redirect picks the regional
data host automatically (US → `api-mifit.huami.com`, CN → `api-mifit-cn.huami.com`,
DE/FR/IT/ES/GB/NL/PL/RU/TR/SE/NO/FI/DK → `api-mifit-de.huami.com`); you can also
pin it explicitly with `--zepp-country-code` or `ZEPP_COUNTRY_CODE`.

The `summary` and `data_hr` fields from `/v1/data/band_data.json` are returned
as raw base64 **and** decoded into typed structs so the CLI can render them.
Workout `hrSeries`/`paceSeries`/`altitudeSeries`/`powerSeries`/`stepSeries` are
decoded from Zepp's delta-encoded 2-byte shorts back into absolute series.

Recent Zepp app versions expose the energy score behind **BioCharge** /
**HybridCharge** through `/v2/users/me/events` as `Charge/insight_data` for some
accounts and app builds. The CLI exposes that stream directly as
`zepp hybridcharge` and `zepp biocharge`, while keeping the lower-level
readiness/body-battery/health-summary inputs available when you need to inspect
the raw components.

- `token`
  Invocation: `icu zepp token --email EMAIL [--password PASSWORD] [--web] [--android-unsafe] [--zepp-base-url URL] [--allow-insecure-zepp-host]`
  Notes: Obtain Zepp API tokens without saving to config. The default is the web login; `--web` is a deprecated alias and can be omitted (one-line note on stderr). `--web=false` does not select the Android path. `--android-unsafe` uses the Android login and can sign out the phone app; `--android-unsafe --web=false` is allowed and uses the Android path. This debugging command outputs the tokens in plaintext.
  Example: `icu zepp token --email jane@example.com` (the CLI will prompt for the password if it is not provided).

- `login`
  Invocation: `icu zepp login --email EMAIL [--password PASSWORD] [--web] [--android-unsafe] [--zepp-base-url URL] [--allow-insecure-zepp-host] [--reauthenticate]`
  Persists `zeppLoginToken`, `zeppAppToken`, `zeppUserId` and `zeppCountryCode`
  in the config file. The default is the web login (`com.huami.webapp`). It
  uses `/registrations/<email>/tokens` and `/v2/client/login`, reuses the
  saved config for subsequent reads, and preserves any existing Android
  installation UUID. `--web` is a deprecated alias for that default and
  can be omitted; the CLI prints `Note: --web is the default and can be
  omitted.` on stderr. `--web=false` does not select the Android path.
  `--android-unsafe` uses the older Android login (`com.huami.midong`). It
  can sign out the phone Zepp app. That path reuses `zeppDeviceId` or saves
  a generated UUID on first success. No other command, flag, environment
  variable or default reaches the Android login. `--web` or `--web=true`
  cannot be combined with `--android-unsafe`. `--android-unsafe --web=false`
  is allowed and uses the Android path. With saved credentials, login
  requires `--reauthenticate` before prompting or making requests.
  `--zepp-base-url URL` sends both requests to the specified base. It must
  use HTTPS or a loopback host. Non-Zepp HTTPS hosts require
  `--allow-insecure-zepp-host`. In Android mode the registration path is
  `/v2/registrations/tokens`. Without a base override the Android mode
  accepts `ZEPP_TOKENS_URL` and `ZEPP_LOGIN_URL` together. In the default
  web mode, use `--zepp-base-url` when either variable is set. The global
  intervals.icu `--base-url` only applies to that API.
  The command `icu zepp login --email jane@example.com` prompts for the password.
  [Zepp mock walkthrough](zepp-session.md#verify-with-icu-mock).

- `logout`
  Invocation: `icu zepp logout`
  Notes: Clears the saved Zepp credentials and account metadata (`zeppLoginToken`, `zeppAppToken`, `zeppUserId`, `zeppCountryCode`). Retains the CLI installation UUID (`zeppDeviceId`).
  Example: `icu zepp logout`

- `status`
  Invocation: `icu zepp status`
  Reports whether a login token is configured. When both tokens and the user
  ID resolve, it reads the Zepp user profile to determine `valid`.
  Example: `icu zepp status`

- `profile`
  Invocation: `icu zepp profile`
  Notes: Calls `/v2/user/info` on the regional data host. Falls back to the
  global host on error. Verified 2026-11-26.
  Example: `icu zepp profile`

- `summary`
  Invocation: `icu zepp summary --oldest DATE --newest DATE`
  Notes: Calls `/v1/data/band_data.json` and decodes the base64-packed
  `summary` field into step and sleep totals. Verified 2026-11-26 (steps,
  calories, distance and stages present in the response shape).
  Example: `icu zepp summary --oldest 2026-05-01 --newest 2026-05-07`

- `sleep`
  Invocation: `icu zepp sleep --oldest DATE --newest DATE`
  Notes: Decodes the `slp` block (light/deep minutes, stages) from
  `band_data.json`. Stages carry the raw `mode` (minutes-since-midnight
  `start`/`stop`, plus `startEpoch`/`endEpoch`) and a derived `modeLabel`:
  `4` = light, `5` = deep, `7` = awake, `8` = REM; any other mode reports
  `"unknown"`. Cross-midnight stages are counted with wrap-around, and
  stages after a wrap are anchored to the next day (epochs stay contiguous
  across the night). Verified 2026-11-26: the stage shape, mode mapping
  and epoch anchoring match the response shape.
  Example: `icu zepp sleep --oldest 2026-05-01 --newest 2026-05-07`

- `heart-rate`
  Invocation: `icu zepp heart-rate --source band|app --oldest DATE --newest DATE`
  Notes: Calls `/v1/data/band_data.json` and decodes the binary `data_hr`
  field (1440 bytes per day, one unsigned byte per minute); sentinel
  values 254 (no read) and 255 (not required) are mapped to bpm 0 and keep
  their minute timestamp. Timestamps are anchored to UTC midnight of the
  day plus the minute offset — the band_data capture carries no zone or
  offset evidence (only `date_time`, `sync`/`st`/`ed` epochs and the
  per-minute byte index), so the instant of minute i cannot be
  reconstructed from the capture. The default never reads the current
  profile, the system timezone or the machine, so re-exporting the same
  record yields the same timestamps regardless of where the CLI runs or
  which profile is configured. Any change to the meaning of a past record
  (e.g. reinterpreting the minutes as local wall-clock time) requires
  explicit evidence of the capture's encoding and a deliberate decision.
  Source `app`
  calls `/users/{id}/heartRate` on the regional data host and returns one
  flat item per 7-day window (`type`, `generatedTime` in epoch seconds,
  `deviceSource`, `timeZone`, `heartRateData` base64, `deviceId`) — not
  per-day items. The item's `date` follows its own `timeZone` (IANA name or
  hour offset such as `-5`; UTC when missing). The CLI stamps the item at `generatedTime * 1000`, keeps
  the base64 payload in `extra`, and reports heart rate as 0 (the payload
  format is not decoded). Verified 2026-11-26: the band source returns one
  point per minute; the app source returns one flat item per 7-day window
  (`heartRateData` base64, `hr: 0`).
  Example: `icu zepp heart-rate --source app --oldest 2026-05-01 --newest 2026-05-01`

- `spo2`
  Invocation: `icu zepp spo2 --oldest DATE --newest DATE`
  Notes: Calls `/users/{id}/events?eventType=blood_oxygen` on the events host
  `api-mifit.zepp.com` (see "Legacy events request" below). The `extra`
  field is a JSON-encoded string parsed into a typed `SpO2Reading.Extra`
  map. Unverified: the earlier request form got a 500; if the new form is
  rejected too, the CLI reports the series, the endpoint and the likely
  cause. The ODI windows are also available via `spo2-windows`.
  Example: `icu zepp spo2 --oldest 2026-05-01 --newest 2026-05-07`

- `stress`
  Invocation: `icu zepp stress --oldest DATE --newest DATE`
  Notes: Calls `/users/{id}/events?eventType=all_day_stress` on the events
  host. Returns per-day min/max/avg/relax%/normal%/medium%/high%.
  Unverified (see "Legacy events request" below); the per-minute stress
  series (`stress-minute`) is verified and available too.
  Example: `icu zepp stress --oldest 2026-05-01 --newest 2026-05-07`

- `pai`
  Invocation: `icu zepp pai --oldest DATE --newest DATE`
  Notes: Calls `/users/{id}/events?eventType=PaiHealthInfo` on the events
  host. Returns per-day PAI score, resting HR, max HR, and per-zone
  minutes/PAI. Unverified (see "Legacy events request" below).

  Legacy events request (stress, spo2, pai): `GET /users/{id}/events` with
  `eventType`, `from`/`to` in epoch milliseconds, `userId` and `limit=200`,
  following the response's `next.timestamp` cursor, and the same
  `Appname`/`Appplatform` headers as the working `/v2/users/me/events`
  calls. The earlier form (no app headers, no `userId`, `limit=1000`) got
  HTTP 500. Sources: ha-zepp, zepp-health-cli and amazfit-mcp.
  Example: `icu zepp pai --oldest 2026-05-01 --newest 2026-05-07`

- `events`
  Invocation: `icu zepp events --preset NAME --oldest YYYY-MM-DD --newest YYYY-MM-DD [--raw]`
  Notes: Calls `/v2/users/me/events` on the Zepp events host
  `api-mifit.zepp.com`. Presets map
  to Zepp `eventType`/`subType` pairs (e.g. `body-battery` →
  `Charge`/`real_data`). Use `icu zepp events --help` to list presets.
  Verified 2026-11-26: `body-battery` returns an object payload
  (`extra.value` with `samples[]`).
  Example: `icu zepp events --preset body-battery --oldest 2026-06-01 --newest 2026-06-07`
  Notes: Non-numeric `value` payloads (objects, JSON-in-string) are kept under `extra.value`. `--raw` prints the Zepp response as received with defense-in-depth redaction to `"[redacted]"`: (1) denylist: keys naming identifiers, personal data, location, secrets or links (case-insensitive, `_`/`-`/`.` ignored; e.g. userId, uid, deviceId(s), sn, serial, imei/imsi/iccid, uuid/guid, mac, email, phone, name, birthday, gender, lat/lon, gps, address, ip, ssid, timezone, token, access/refresh, auth, sign/signature, key, session, cookie, url, avatar, account, and any key ending in `id`/`ids`/`url`/`key`/`token`/`name` except words like `valid`, `paid`) lose their value whatever its type; (2) allowlist: every other string is redacted unless its key is a known-safe field and the string has that field's shape: ISO date/time, `HH:MM`/`HH:MM:SS`, or a 10-digit (s) / 13-digit (ms) epoch between 2000 and 2100 for date/day/time/timestamp/startTime/endTime; only a known Zepp enum (the v2 preset eventType/subType values such as `Charge`, `HRVRMSSD`, `watch_score`, plus `OK`/`SUCCESS`/...), compared ignoring case and `_`/`-`/`.`/space, for eventType/subType/type/unit/status/result, and under `unit` also a known unit with its exact spelling (`ms`, `bpm`, `kg`, `%`, ...); there is no pattern fallback, so any name in code case is redacted; a number of up to 6 digits (optional sign and decimals) for value/hrv/sdnn/rmssd/sleepHRV/score/samples/skinTemp*; up to 8 digits for `s` (sample offset in ms); inside `samples[]`, numbers under `s`, `e` and `u` are kept only as non-negative integers up to 86,400,000 (one day in ms); outside `samples[]`, `u` and `e` only up to 65535; the same bounds apply when these values are numeric strings; strings inside arrays are never allowlisted; numbers and booleans are kept, except numbers whose integer part has 9+ digits (floats and exponents included, e.g. `123456789.0`, `1.23456789e8`), unless an integer 10/13-digit epoch between 2000 and 2100 under a time key; also denied: any key containing device (deviceSource, deviceType, deviceModel, ...), firmware, hardware, hwVer/fwVer, productId/productVer, vendor, brand, model, bluetooth, sourceId, meid, esn, plus birth, dob, zip, postcode, city, country, region, geo, coord, position, owner, friend, member, wearer, host, msisdn, and `ip` as an exact key or ipaddr/ipv4/ipv6/clientIp-style names (not as a fragment, so tip/trip/chip stay); (3) value scrubbing: emails, MACs, JWTs, UUIDs, URLs, IPv4/IPv6 addresses, 24+ char base64 or 12+ char hex blobs and JSON-looking strings that do not parse are redacted even under safe keys; (4) JSON inside strings (also double-encoded) is redacted with the same rules; (5) object keys that are only digits or 8+ hex chars become `[redacted-key-N]`. Responses over 32 MiB are refused. Accepted risks: a number of up to 6 digits under a metric key, an integer of up to 8 digits under any non-denied key are printed; an identifier in one of those forms would show. A non-JSON response is not printed.

- `hrv`
  Invocation: `icu zepp hrv --metric sdnn|rmssd|sleephrv --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Fetches nightly HRV from `/v2/users/me/events`. Default metric is
  `sleephrv` — the nightly value the Zepp app shows (readiness `sleepHRV`,
  the source `wellness sync` writes). `rmssd` is the mean of the night's
  samples (an approximation, not the app's nightly value). `sdnn` may be
  empty. Verified 2026-11-26: `rmssd` returns the mean of each night's
  samples and `sleephrv` returns the nightly value; the `sdnn` shape is
  unverified.
  Example: `icu zepp hrv --oldest 2026-06-01 --newest 2026-06-07`

- `readiness`
  Invocation: `icu zepp readiness --oldest YYYY-MM-DD --newest YYYY-MM-DD [--raw]`
  Notes: Daily readiness scores from `/v2/users/me/events`. The real shape
  carries `value` as an object (`sleepHRV`, `rdnsScore`, `hrvScore`, …),
  so no scalar `score` is available: the record keeps `score: 0` and the
  full object under `extra.value` (verified 2026-11-26). Read the nightly HRV via `zepp hrv --metric sleephrv`.
  Example: `icu zepp readiness --oldest 2026-06-01 --newest 2026-06-07`

- `body-battery`
  Invocation: `icu zepp body-battery --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Body-battery / Charge levels from `/v2/users/me/events`
  (`Charge`/`real_data`). The real shape carries `value` as an object
  (`startTime`, `samples[]` with `s`/`total`/`mental`/`physical`/`status`/
  `jsonExtra`) — verified 2026-11-26 and pinned by the anonymized
  real-shape fixture. No scalar `level` is
  available: the record keeps `level: 0` and the full object under
  `extra.value`.
  Example: `icu zepp body-battery --oldest 2026-06-01 --newest 2026-06-07`

- `hybridcharge`
  Invocation: `icu zepp hybridcharge --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: HybridCharge energy scores from `/v2/users/me/events` using `Charge/insight_data`. Zepp app 10.4+ renamed BioCharge to HybridCharge. The real shape carries `value` as an object with `samples` (verified 2026-11-26 and pinned by the anonymized real-shape fixture), so no scalar `score` is available: the record keeps `score: 0` and the full object under `extra.value`.
  Example: `icu zepp hybridcharge --oldest 2026-06-01 --newest 2026-06-07`

- `biocharge`
  Invocation: `icu zepp biocharge --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Alias for `zepp hybridcharge` for older Zepp terminology. Same caveat: the real shape is an object payload, so `score` stays 0 and `extra.value` carries the full object. Verified 2026-11-26.
  Example: `icu zepp biocharge --oldest 2026-06-01 --newest 2026-06-07`

- `health-summary`
  Invocation: `icu zepp health-summary --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Daily health summaries from `/v2/users/me/events`
  (`DailyHealth/summary`). The real shape carries `value` as an object
  (`samples[]` with `totalSteps`/`totalCalories`/`totalBurningDuration`/
  `stepGoal`/`calorieGoal`/`burningDurationGoal`/`hyroxCount`/`dateString`,
  timestamped at `startTime`) — verified 2026-11-26 and pinned by the
  anonymized real-shape fixture. No scalar `value` is available: the record keeps `value: 0` and
  the full object under `extra.value`.
  Example: `icu zepp health-summary --oldest 2026-06-01 --newest 2026-06-07`

- `mood`
  Invocation: `icu zepp mood --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Mood / emotion readings from `/v2/users/me/events`
  (`Emotion/real_data`). The shape is unverified; the decoder keeps any
  payload under `extra.value`.
  Example: `icu zepp mood --oldest 2026-06-01 --newest 2026-06-07`

- `skin-temp`
  Invocation: `icu zepp skin-temp --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Skin temperature delta readings from `/v2/users/me/events`
  (`skinTemp/real_data`). The shape is unverified; the decoder keeps
  any payload under `extra.value`.
  Example: `icu zepp skin-temp --oldest 2026-06-01 --newest 2026-06-07`

- `weight`
  Invocation: `icu zepp weight --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Weight measurements from `/users/{id}/members/-1/weightRecords` on
  the regional data host. The shape is unverified.
  Example: `icu zepp weight --oldest 2026-06-01 --newest 2026-06-07`

- `manual-data`
  Invocation: `icu zepp manual-data [--type TYPE] --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Manually entered wellness records from `/v1/user/manualData.json`
  on the regional data host. The endpoint takes `userid` and a record
  `type` (default `sleep` when `--type` is omitted; an empty `--type` is an
  error), not a date range, so the CLI filters the records by date (form
  from zepp-health-cli). The earlier `from`/`to` form
  got a 400. The shape is unverified; a rejected request names the series
  and the likely cause.
  Example: `icu zepp manual-data --oldest 2026-06-01 --newest 2026-06-07`

- `second-heart-rate`
  Invocation: `icu zepp second-heart-rate --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Per-second heart-rate COS file index from
  `/users/me/fileInfo/events`. Blobs are not downloaded or parsed (the blob
  format is not documented and is not invented here). The URL in each entry
  may carry a temporary signature, so the CLI redacts it (userinfo, query and
  fragment stripped) in its output — do not paste CLI output into shared
  places. The library (`ZeppClient.SecondHeartRateFiles`) keeps the raw URL
  for programmatic callers that download the blobs themselves. The shape
  is unverified.
  Example: `icu zepp second-heart-rate --oldest 2026-06-01 --newest 2026-06-07`

- `spo2-windows`
  Invocation: `icu zepp spo2-windows --date YYYY-MM-DD [--timezone TZ]`
  Notes: SpO2 ODI windows for a single day from
  `/users/{id}/events/dateString`. Defaults to `UTC`. Verified 2026-11-26
  (ODI window items with `odi` and `score`).
  Example: `icu zepp spo2-windows --date 2026-06-07`

- `stress-minute`
  Invocation: `icu zepp stress-minute --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Per-minute stress readings from `/v2/users/me/events`
  (`Charge`/`stress_data`). The real shape carries `value` as an object
  (`startTime`, `samples[]` with `s`/`u`/`stressInfo`/`minuteOfDay`, some
  samples with `e`) — verified 2026-11-26 and pinned by the anonymized
  real-shape fixture. No scalar `stress` is available: the record
  keeps `stress: 0` and the full object under `extra.value`.
  Example: `icu zepp stress-minute --oldest 2026-06-01 --newest 2026-06-07`

- `respiratory-rate`
  Invocation: `icu zepp respiratory-rate --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Overnight respiratory rate readings from `/v2/users/me/events`
  (`RespiratoryRate/real_data`). The real shape carries `value` as an object
  (`measurements` base64-encoded, `timeZone`) — verified 2026-11-26 and
  pinned by the anonymized real-shape fixture. No scalar `rate`
  is available: the record keeps `rate: 0` and the full object under
  `extra.value`.
  Example: `icu zepp respiratory-rate --oldest 2026-06-01 --newest 2026-06-07`

- `blood-pressure`
  Invocation: `icu zepp blood-pressure --source watch|user --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Blood-pressure readings. Default source `watch` uses
  `/v2/users/me/events` (`blood_pressure/real_data`); `user` uses
  `/users/me/bloodPressure` with `days`, `toDate` (YYYY-MM-DD) and
  `sourceArrayStr` (form from zepp-health-cli; the earlier `from`/`to` form
  got a 400). Both shapes are unverified; a rejected request names the
  series and the likely cause.
  Example: `icu zepp blood-pressure --source user --oldest 2026-06-01 --newest 2026-06-07`

- `sport-load`
  Invocation: `icu zepp sport-load --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: Daily training load from `/v2/watch/users/{id}/WatchSportStatistics/SPORT_LOAD`
  with `startDay`/`endDay` (YYYY-MM-DD), `limit=900` and `isReverse=true`
  (form from zepp-health-cli and ha-zepp; the earlier `from`/`to` epoch form
  got a 500). The shape is unverified.
  Example: `icu zepp sport-load --oldest 2026-06-01 --newest 2026-06-07`

- `vo2`
  Invocation: `icu zepp vo2 --oldest YYYY-MM-DD --newest YYYY-MM-DD`
  Notes: VO2 max estimates from `/v2/watch/users/{id}/WatchSportStatistics/VO2_MAX`,
  same request form as `sport-load`. The shape is unverified.
  Example: `icu zepp vo2 --oldest 2026-06-01 --newest 2026-06-07`

- `workouts`
  Invocation: `icu zepp workouts [--sport NAME] --oldest DATE --newest DATE`
  Notes: Calls `/v1/sport/{sport}/history.json` (default `run`). Supports
  pagination via the internal `next` cursor (the CLI follows it
  transparently). The newest-first ordering is verified 2026-11-26
  (items carry trackId/sportType/endTime/duration/source).
  Example: `icu zepp workouts --sport walking --oldest 2026-05-01 --newest 2026-05-31`

- `workout`
  Invocation: `icu zepp workout [--sport NAME] [--source SOURCE] [--hr-series json|csv] [--fit PATH] TRACKID`
  Notes: Calls `/v1/sport/run/detail.json` for every sport (other segments
  404) with `trackid`, `userid` and the workout's own `source` from the
  history summary. Without `--source` the CLI looks the source up in
  `/v1/sport/run/history.json`. An empty `--source` is an error. Form from amazfit-mcp and the Mi Fit and
  Zepp workout exporter; the earlier per-sport path with a made-up
  `source` returned an empty detail. An empty detail is reported as an
  error naming the trackid and source.
  `distance` may arrive as a JSON number or a string: a numeric string is
  read as the number; an empty or whitespace-only string is unknown (0);
  a non-numeric or negative value is an error that names `data.distance`
  (the raw value is not printed). There is no evidence that this field is a series
  or array, so those forms are treated as non-numeric.
  `hrSamples` is the per-second heart rate from the detail `heart_rate`
  field, read the way the public Mi Fit and Zepp workout exporter reads it:
  `dt,dhr;dt,dhr;...`, both deltas from the previous pair, the first pair
  absolute, an empty `dt` meaning 1 s. Each sample has `offsetSec` (from the
  start), `epochSec` (start + offset; start is `startTime` when present,
  else the trackid) and `bpm`. A malformed pair, or a time delta that
  takes the offset past 48 h (172800 s, which also rules out offset/epoch
  overflow), is an error naming the pair position. A sample outside
  20-250 bpm (including 0, a common sensor drop-out) is dropped, not an
  error: the offset still accumulates, so later samples keep their times
  and the series does not shift. The count of dropped samples is
  `droppedSamples` in the default JSON and the `--fit` summary, and a
  note on stderr (including with `--hr-series`). If every sample is
  dropped, the command errors (`no valid heart_rate samples remain`) and
  `--fit` writes no file. The series is capped at 86400 kept samples
  (24 h at 1 Hz); a longer series is an error. `--hr-series json` prints
  only the kept samples as a JSON array (`[]` when there are none);
  `--hr-series csv` prints `offset_sec,epoch_sec,bpm` rows.
  `--fit PATH` writes the samples as a FIT activity file: file_id (type
  activity), a timer start event, one record per sample (timestamp,
  heart_rate), a timer stop event, one lap, one session and one activity
  message; FIT 1.0 header with header CRC and file CRC; timestamps are FIT
  epoch seconds (UTC, since 1989-12-31T00:00:00Z). The start is the series
  base (first sample time minus its offset) and the end the last sample;
  elapsed and timer time are end minus start (the detail carries no pause
  data). Sport comes from the history `type` (the real detail has none):
  10 (stationary bike) is cycling / indoor_cycling, every other value is
  generic / generic; if the type lookup fails the file is still written as
  generic with a note on stderr. A workout without HR samples, or with
  none left after dropping out-of-range readings, is an error and writes
  no file. An existing file is never overwritten; the file is created
  with mode 0600. The command prints a JSON summary (path, sport,
  records, start, elapsed, average and max HR, bytes, droppedSamples).
  `--fit` cannot be combined with `--hr-series`. Nothing is uploaded anywhere: upload the file
  to intervals.icu yourself.
  Example: `icu zepp workout --hr-series csv TRACKID`
  Example: `icu zepp workout --fit ride.fit TRACKID`

Note: no electrocardiogram (ECG/EKG) series exists in the CLI and the US
backend does not support it — ECG is not available for US accounts.

## workouts

- `list`
  Invocation: `icu workouts list`
  Example: `icu workouts list`

- `get`
  Invocation: `icu workouts get <id>`
  Example: `icu workouts get 88`

- `calculate`
  Invocation: `icu workouts calculate --ftp N --desc DESC`
  Notes: Calculates planned cycling duration, average power, normalized power, IF, and TSS locally without an API key or any network requests. Other workouts commands still require authentication. Supported description grammar is line-oriented: `- 10m ramp 55-75%`, `- 10m 65-75%` (midpoint), `- 5m 90%`, `- 5m 200w`, `- 5m Z2`, compound durations such as `- 2m30s 80%` or `- 1h30m 60%` (units in h, m, s order), and repeat blocks such as `3x` followed by either indented child steps or the intervals.icu native form (un-indented `-` steps closed by a blank line). Step forms are those of `events create --calculate-load`; it runs offline, so power zones always use the default bands and a `note:` says so on stderr. Targets above 300% FTP add a `warning:` on stderr and an entry in `warnings` in the JSON.
  Example: `icu workouts calculate --ftp 300 --desc "- 60m 70%"`

- `create`
  Invocation: `icu workouts create --name NAME [--type Ride] [--folder-id ID] [--desc DESC] [--training-load N] [--moving-time SECS]`
  Defaults: `Ride`
  Notes: `--moving-time` is supported even though it is omitted from help text.
  Example: `icu workouts create --name "Tempo 3x12" --type Ride --training-load 78 --moving-time 4200`

- `update`
  Invocation: `icu workouts update <id> [--name NAME] [--desc DESC]`
  Example: `icu workouts update 88 --name "Tempo 3x12 v2"`

- `delete`
  Invocation: `icu workouts delete <id>`
  Example: `icu workouts delete 88`

- `tags`
  Invocation: `icu workouts tags`
  Example: `icu workouts tags`
