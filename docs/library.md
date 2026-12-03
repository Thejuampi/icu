# Library Guide

`github.com/Thejuampi/icu` exposes the reusable Go package behind the CLI.
It is intended for applications that want direct access to the Intervals.icu API, config helpers, output writers, and analysis functions without shelling out to the binary.

## Install

```bash
go get github.com/Thejuampi/icu@latest
```

## Breaking Changes

**`Event.Indoor` changed from `bool` to `*bool` (wave-1a, icu-web-parity).** `nil` and `false` both
mean "not asserted indoor" — the pre-existing zero-value semantics are preserved; only a non-nil
pointer to `true` means the event is confirmed indoor. This lets the FTP resolver (see
[FTP Selection](#ftp-selection) below) distinguish "we don't know" from "the API said false" — the
Intervals.icu API frequently omits or nulls this field (151 of 253 planned events in one measured
account carry `indoor: null`).

The module has never been tagged (`git tag -l` is empty), so it is pre-1.0 and this is a sanctioned
exported-field type change under Go's own module-versioning convention: no migration section and no
`/v2` module path bump. Effects:

- Code that read `Event.Indoor` as a bare `bool` will fail to compile and must add a nil check
  (`ev.Indoor != nil && *ev.Indoor`). No production call site in this repository did so before this
  change; if you vendor this package, check your own call sites.
- `EventEx.Indoor` (the write-path struct used by `events create`/`events update` and by
  `rebalance`/`plan` operation bodies) is **unaffected** and stays `bool`; this change does not touch
  any write payload.
- `Event.MarshalJSON` reproduces the old wire form byte-for-byte: `nil` and `false` both omit the
  `"indoor"` key, and only `true` emits it. JSON consumers of this package's HTTP responses see no
  change on the wire.

## New Emit-Only Activity Fields (wave-4/A2)

`Activity` gained nine new exported fields carrying wire data the Intervals.icu API already returned but this package previously dropped on unmarshal. All nine are **emit-only** (see `AGENTS.md`'s "Emit-Only Field Classification"): they round-trip through `Activity`'s JSON marshaling for a caller with programmatic needs to read verbatim, but no function in this package computes anything from them. Each is `nil` when the API omitted or nulled it — pointer + `omitempty`, matching the package's existing convention that an absent optional numeric field must never read as a measured zero.

| Field | Type | JSON tag |
| --- | --- | --- |
| `PolarizationIndex` | `*float64` | `polarizationIndex` |
| `SSCP` | `*float64` | `ssCp` |
| `SSWPrime` | `*float64` | `ssWPrime` |
| `SSPMax` | `*float64` | `ssPMax` |
| `CarbsUsed` | `*int` | `carbsUsed` |
| `CarbsIngested` | `*int` | `carbsIngested` |
| `RollingFTPDelta` | `*int` | `icuRollingFtpDelta` |
| `PowerField` | `*string` | `powerField` |
| `HRR` | `*HRRMeasurement` | `icuHrr` |

`HRRMeasurement` is a heart-rate-recovery reading with one closed 8-key shape (not an opaque blob, and not the same thing as the package's existing pure `HeartRateRecovery(hr []float64, peakIndex, windowSize int) float64` computation in `metrics.go`, which it neither wraps nor replaces):

| Field | Type | JSON tag |
| --- | --- | --- |
| `StartIndex` | `int` | `startIndex` |
| `EndIndex` | `int` | `endIndex` |
| `StartTime` | `int` | `startTime` |
| `EndTime` | `int` | `endTime` |
| `StartBPM` | `int` | `startBpm` |
| `EndBPM` | `int` | `endBpm` |
| `AverageWatts` | `*int` | `averageWatts` (nullable; observed `null` on every non-null `HRR` record in this project's anonymized wave-2 corpus fixture — only a synthetic value exercises it as populated) |
| `HRR` | `int` | `hrr` |

None of these ten fields feed `AnalyzeCyclingActivities`, `AnalyzeMicrocycle`, `BuildRebalanceProposal`, `BuildPlanProposal`, or any other analysis/rebalance/plan entry point — see `docs/analysis.md`'s "Emit-Only Activity Fields" section for the full field table, the dropped-field reasons, and both wave-2 corpus disclosures.

## What The Package Provides

- `Client`: authenticated HTTP client for the supported Intervals.icu resources
- DTOs from `types.go`: activities, wellness, events, sport settings, workouts, routes, chats, and more
- `ZeppClient`: read-only client for Zepp/Amazfit wellness data (sleep, HR,
  SpO2, stress, PAI, steps, workouts). Use it for the same data the Zepp
  mobile app shows that Intervals.icu does not mirror.
- Config and auth helpers: API key, athlete ID, config file storage, and diagnostics
- Output helpers: pretty JSON, compact JSON, CSV, and table writers
- Analysis functions: cycling, wellness, adaptation, training-plan, microcycle, and workout-execution analysis
- Planned workout helpers: parse line-oriented workout descriptions and estimate cycling load from FTP-based power targets

For field-level DTO reference, use `go doc github.com/Thejuampi/icu` or inspect [types.go](../types.go).

## Constructing A Client

```go
package main

import (
	"fmt"

	icu "github.com/Thejuampi/icu"
)

func main() {
	client := icu.NewClient("your-api-key", "0")

	var athlete icu.Athlete
	if err := client.Get("athlete", nil, nil, &athlete); err != nil {
		panic(err)
	}

	fmt.Println(athlete.Name)
}
```

### Options

- `icu.WithHTTPClient(httpClient)`: inject a custom `*http.Client`
- `icu.WithBaseURL(baseURL)`: override the base URL, mainly useful for tests

Example:

```go
client := icu.NewClient(
	apiKey,
	"0",
	icu.WithHTTPClient(customHTTPClient),
	icu.WithBaseURL(testServer.URL),
)
```

## Core Client Methods

- `Get(resource string, parts []string, query map[string]string, result any) error`
- `Post(resource string, parts []string, query map[string]string, body, result any) error`
- `Put(resource string, parts []string, query map[string]string, body, result any) error`
- `Delete(resource string, parts []string, query map[string]string, result any) error`
- `Download(resource string, parts []string, query map[string]string) ([]byte, error)`
- `UploadFile(resource, localPath, filePath string, query map[string]string, result any) error`

The `resource` and `parts` values are the same routing inputs used by the CLI.
For example:

- `client.Get("activities", nil, query, &activities)`
- `client.Get("activity", []string{"i123"}, nil, &activity)`
- `client.Download("events", []string{"123", "download.zwo"}, nil)`

## Config And Auth Helpers

### Resolve values the same way as the CLI

```go
flags := map[string]string{
	"api-key":    "override-key",
	"athlete-id": "0",
}

apiKey := icu.ResolveAPIKey(flags)
athleteID := icu.ResolveAthleteID(flags)
```

Resolution order:

- API key: flag, environment, config file
- athlete ID: flag, environment, config file, default `"0"`

### Persist local config

```go
cfg := &icu.Config{
	APIKey:    "secret",
	AthleteID: "0",
	Output:    "json",
}

if err := icu.SaveConfig(cfg); err != nil {
	panic(err)
}
```

Relevant helpers:

- `ConfigPath() string`
- `LoadConfig() (*Config, error)`
- `SaveConfig(cfg *Config) error`
- `ResolveAPIKey(flags map[string]string) string`
- `ResolveAthleteID(flags map[string]string) string`
- `ResolveOutputFormat(flags map[string]string) OutputFormat`

### Diagnose config sources without exposing secrets

```go
diag := icu.DiagnoseConfig(map[string]string{
	"athlete-id": "0",
})
```

Useful exported types:

- `ConfigDiagnostic`
- `APIKeyDiagnostic`
- `SecretDiagnostic`
- `ConfigValueDiagnostic`

The diagnostic output includes a short fingerprint instead of the raw API key.

## URL And Header Helpers

The package also exports the helpers used by the client transport layer:

- `BuildAuthHeader(apiKey string) string`
- `BuildPath(athleteID, resource string, parts ...string) string`
- `BuildURL(path string, query map[string]string) string`

Example:

```go
path := icu.BuildPath("0", "activities")
url := icu.BuildURL(path, map[string]string{
	"oldest": "2026-05-01",
	"newest": "2026-05-31",
})
```

## Output Helpers

The package can write common render formats to any `io.Writer`:

- `WriteJSON`
- `WriteCompactJSON`
- `WriteCSV`
- `WriteTable`

Example:

```go
import "os"

if err := icu.WriteJSON(os.Stdout, athlete); err != nil {
	panic(err)
}
```

## Analysis Entry Points

The analysis functions operate on already-fetched DTOs and do not perform network I/O themselves.

## Planned Workout Load

Use `ParseWorkoutDescription` and `EstimatePlannedLoad` to calculate planned cycling duration, average power, normalized power, IF, and TSS without contacting Intervals.icu.

```go
doc, err := icu.ParseWorkoutDescription("- 60m 70%")
if err != nil {
	panic(err)
}

estimate := icu.EstimatePlannedLoad(doc, 300)
fmt.Println(estimate.TrainingLoad)
```

The parser intentionally supports the explicit line-oriented grammar used by the CLI planning workflow: single steps like `- 10m 55-75%`, steady targets like `- 5m 90%`, compound durations like `- 2m30s 80%` (units in h, m, s order), and repeat blocks like `3x` followed by either indented child steps or the intervals.icu native form (un-indented `-` steps closed by a blank line). Unsupported text returns `ErrWorkoutDescriptionUnsupported` instead of guessing.

### FTP Selection

`ResolveFTP` is the single rule for choosing a session's indoor-vs-outdoor FTP, replacing three
rules that used to disagree on the same activity. It is pure and does no I/O.

```go
selection := icu.ResolveFTP(icu.FTPRequest{
	Type:     "VirtualRide",
	Entity:   icu.FTPEntityActivity, // or icu.FTPEntityEvent
	Trainer:  nil,                   // *bool; nil means "no flag evidence"
	Settings: &sportSettings,
})

fmt.Println(selection.Watts, selection.Source, selection.Confidence)
```

`FTPEntity` selects which of two resolution tables applies. `Ride` resolves differently by entity:
it is an outdoor-default class for a completed activity, but a flag-decided ambiguous class for a
planned event. The two tables are deliberately not merged into one — do not assume a rule that holds
for activities also describes events, or vice versa.

`FTPRequest.Trainer` (activity) and `FTPRequest.EventIndoor` (event) are the two environment flags —
evidence, never the sole discriminator for a type-inherent class. `FTPRequest.StubShape` marks a
record with the STRAVA-stub shape (five keys, `_note` present, `source == "STRAVA"`); when set, it
short-circuits both partitions to `not_a_record` before `Type` is even inspected.

`FTPClass` is total over five values:

| Value | Meaning |
| --- | --- |
| `indoor` | Type is inherently indoor (`VirtualRide`, `IndoorCycling` — see `icu.IndoorCyclingTypes`). A `false`/absent flag is ignored; only an explicit `true` can raise `Disagreement`. |
| `outdoor` | Activity-only: `Ride` defaults to outdoor unless `Trainer` is explicitly `true`. |
| `ambiguous` | Any other cycling type. The flag decides when present; on the activity partition an absent flag resolves `unknown`/`low` confidence, but on the event partition an absent flag still resolves confidently (`type_default`/`medium`), never `low`. |
| `not_applicable` | A non-cycling type (`Walk`, `Run`, `VirtualRun`, `WeightTraining`, `Workout`, plus `NOTE` for events) or an empty type string. No FTP-backed value applies; `Applicable` is `false`. |
| `not_a_record` | The record is a STRAVA stub (five keys, `_note` present, `source == "STRAVA"`) — not a real activity. Gets no load, no time, no slot, and no pairing. `Applicable` is `false`, same as `not_applicable`, but the two are distinct classes: one means "this type doesn't use FTP," the other means "this isn't a session at all." |

`Confidence` is a three-tier contract, not a bare bool — the two are not equally trustworthy:

| Tier | When | Operational meaning |
| --- | --- | --- |
| `high` | `Source: type_inherent` only | This type cannot be otherwise (a `VirtualRide` is never really outdoors). |
| `medium` | `Source: type_default` or `flag_asserted` | **Interpretation:** proceeds and prescribes/reports at this FTP — it is weaker evidence than `high`, not a reason to distrust the number, and it is a different thing from `low`. `type_default` means the type alone decided (no per-record flag exists or was needed); `flag_asserted` means a per-record `Trainer`/`EventIndoor` flag (or `--session-environment`) decided an otherwise-ambiguous type — evidence of the same weight as the type default, not stronger proof. |
| `low` | `Source: unknown` | No type default and no flag — only reachable on the **activity** partition's `ambiguous` class; the **event** partition (what `rebalance`/`plan` resolve) never produces `low` (an ambiguous event with no flag resolves `type_default`/`medium` instead). `Warning` is populated. Per D-10c: read/analysis call sites proceed and warn; write/prescription call sites would refuse with `ftp_confidence_low` or require `--session-environment` — but since the event partition never reaches `low`, this refusal has no live trigger in `rebalance`/`plan` today. |

`FTPSelection.Disagreement` is `true` exactly when a flag contradicts its class's own default
direction (a `false` flag on an `indoor`-class type, or a `true` flag on outdoor-default `Ride`). It
is always `false` for `ambiguous`, which has no default to contradict — the flag decides outright.

`FTPSelection.ZoneWatts` is returned by the same call that yields `Watts`, derived from
`SportSettings.PowerZones` (percentages) and the selected watts. There is no separate zone lookup:
the API's zone table is one array of percentages shared by whichever FTP applies.

`FTPRequest.Explicit` carries `--session-environment` (`"indoor"` | `"outdoor"`, `nil`/`""` means no
override). It decides the environment for the `ambiguous`/`type_default` classes at `medium`
confidence, and never overrides a `type_inherent` resolution — "this type cannot be otherwise"
outranks a per-invocation scalar. `rebalance`/`plan` refuse outright, naming the mixed week, rather
than apply `Explicit` to a week whose sessions already imply different environments by type (a
`VirtualRide` alongside a `Ride`): a single scalar cannot describe both, and applying it anyway would
reintroduce the one-FTP-per-week assumption this rule removes.

`ResolveFTP` is wired into `rebalance`, `plan`, and the `analysis workout` command output: `rebalance`
and `plan` call it once per calendar event/session (`FTPEntityEvent`) via each proposal's own
`resolveEventFTP` helper, and `analysis workout` calls it once per completed activity
(`FTPEntityActivity`). See `docs/rebalance.md` and `docs/plan.md` for the per-session `ftpApplied`/
`ftpSource`/`confidence` output fields, and `docs/analysis.md` for the read-path equivalents.

### Cycling analysis

```go
analysis := icu.AnalyzeCyclingActivities(activities, icu.AnalysisOptions{
	StartDate:             "2026-05-01",
	EndDate:               "2026-05-31",
	MinIncludedActivities: 0, // D-4: no default; 0 disables the threshold entirely
})
```

`ClassifyActivityValidity` (D-2/D-24) is the single source of two judgements every consumer of an
`[]Activity` slice must respect, rather than re-deriving them: whether an activity is a D-24
STRAVA-stub (`Class: not_a_record`, 5 raw keys, `_note` present, `source == "STRAVA"` — not a
session at all, excluded from every count and pairing) and, for a real activity, which
`icu_ignore_*` scope (`power`/`hr`/`all`, D-2's per-flag/union rule) it drops out of.
`ExcludeStubActivities`/`StubActivitiesOnly` (`activity_validity.go`) are the shared choke point
every stub-sensitive caller passes an activity slice through exactly once — `AnalyzeCyclingActivities`,
`AnalyzeMicrocycle`, and `rebalance`'s `normalizeRebalanceInput`/`RebalanceBaseline` all call this
rather than re-deriving the stub predicate independently (DRY).

`CyclingAnalysis.Validity` (D-3) and `CyclingAnalysis.Load.ByChannel`/`.Divergence` (D-23/T2.5) are
documented field-by-field in `docs/analysis.md`, including the **inertness statement**: ignore-flag
filtering is implemented and unit-tested, but has been measured `false` on every activity in
this project's own anonymized wave-2 corpus fixture (`testdata/wave2_live_corpus.json`) — do not report a
number change as caused by ignore-flag filtering without checking `Validity.Excluded > 0` for that
specific analysis.

D-4's structural refusal (a section's `NIncluded == 0`) keeps that section's already-zero fields in
place and adds a named warning instead of restructuring the output type into pointers (D-6 declined
restructuring); see `docs/analysis.md` for the exact warning strings.

### Wellness analysis

```go
wellnessAnalysis := icu.AnalyzeWellness(records, icu.AnalysisOptions{
	StartDate: "2026-05-01",
	EndDate:   "2026-05-31",
})
```

`WellnessAnalysis.HRV` includes the raw latest/mean ratio plus dynamic fields (`RecentMean`, `BaselineMean`, `BaselineMAD`, `ZScore`, and `ZScoreSource`) when enough records exist. The physiology state uses the dynamic recent-vs-baseline HRV signal instead of hard-coded absolute HRV values.

If you have an external recovery score such as Zepp `HybridCharge`/`BioCharge`, attach it before analysis:

```go
records = icu.WithPreferredWellnessScores(records, []icu.DatedWellnessScore{
	{
		Date: "2026-05-31",
		Score: icu.NamedWellnessScore{
			Name:  "zepp_hybridcharge",
			Value: 90,
		},
	},
})
```

`AnalyzeWellness` prefers `Wellness.PreferredScore` over the legacy `SleepScore` for the sleep/recovery signal. The output exposes the chosen source in `WellnessAnalysis.Sleep.ScoreName` and, when mixed coverage forced a fallback, `WellnessAnalysis.Sleep.FallbackScoreName`.

### Adaptation analysis

```go
adaptation := icu.AnalyzeCyclingAdaptation(
	curves,
	model,
	&sportSettings,
	activities,
	&wellnessAnalysis,
	icu.AnalysisOptions{StartDate: "2026-05-01", EndDate: "2026-05-31"},
)
```

### Training-plan analysis

```go
plan := icu.AnalyzeTrainingPlanWithContext(
	activities,
	events,
	icu.TrainingPlanOptions{
		HistoryStartDate: "2026-03-08",
		HistoryEndDate:   "2026-05-30",
		PlanStartDate:    "2026-06-01",
		PlanEndDate:      "2026-06-28",
	},
	icu.TrainingPlanContext{
		SportSettings: &sportSettings,
		Wellness:      &wellnessAnalysis,
		Adaptation:    &adaptation,
	},
)
```

### Coaching context

```go
context := icu.BuildCoachingContext(icu.CoachingContextInputs{
	Athlete:       &athlete,
	SportSettings: &sportSettings,
	Cycling:       &cyclingAnalysis,
	Wellness:      &wellnessAnalysis,
	Plan:          &plan,
	Adaptation:    &adaptation,
	Events:        events,
}, &icu.CoachingContextOptions{
	SportType:         "Ride",
	HistoryStartDate:  "2026-03-08",
	HistoryEndDate:    "2026-05-30",
	PlanStartDate:     "2026-06-01",
	PlanEndDate:       "2026-06-28",
	IncludeAdaptation: true,
})
```

`BuildCoachingContext` is pure and does not mutate the supplied event slice. `calendar.events` and `calendar.notes` serialize as arrays, including `[]` when empty. `dataQuality.warnings` retains façade warnings and adds analyzer warnings with deterministic `cycling:`, `wellness:`, `plan:`, and optional `adaptation:` prefixes while removing exact duplicates.

### Rebalance proposals

```go
proposal := icu.BuildRebalanceProposal(&icu.RebalanceInput{
	Activities:    activities,
	Events:        events,
	SportSettings: &sportSettings,
	Wellness:      &wellnessAnalysis,
	Scope: icu.RebalanceScope{
		StartDate: "2026-06-22",
		EndDate:   "2026-06-28",
	},
	Constraints: icu.RebalanceConstraints{TargetLoad: 354, TargetTolerance: 10, SportType: "Ride", WorkoutTarget: "POWER", StartTime: "07:00", MinSessionMinutes: 20, DurationStepMinutes: 5, AllocationBasis: "explicit_equal"},
})
```

Generated sessions in the proposal expose decision-source fields so consumers can audit where sport type, target type, intensity, duration, start time, allocation, and classification came from.

`BuildRebalanceProposal` is pure and returns an editable JSON-friendly proposal. `DynamicRebalanceTargets` derives Z1/Z2 and capacity context from sport settings or recent cycling history with robust outlier filtering. Use `MarshalRebalanceProposal` to write pretty JSON for review before applying operations through the CLI.

`PreviewCalendarOperations` summarizes pending create/update/cancel ops shared by rebalance and plan proposals. `EventSourceHash` fingerprints an event for drift detection on update/cancel.

`RebalanceContext.TimeAccounting` enumerates sessions whose type does not use FTP at all (D-10 `not_applicable`, e.g. `Run`/`Walk`/`WeightTraining`) with their moving time, so they are visible but never priced (`loadSource: "none"`); `LoadAccounting` is `"partial"` whenever such a session exists in the week, `"complete"` otherwise. No capacity comparison is attempted — there is no per-day time budget in this release.

### Plan proposals

```go
proposal := icu.BuildPlanProposal(&icu.PlanInput{
	NowDate:       "2026-07-27",
	Activities:    activities,
	Events:        events,
	SportSettings: &sportSettings,
	Intent: icu.PlanIntent{
		SchemaVersion: icu.PlanIntentSchemaVersion,
		Oldest:        "2026-07-28",
		Newest:        "2026-08-02",
		FTP:           285,
		Constraints: icu.PlanConstraints{
			AllowCreate: true, AllowUpdate: true,
			DefaultStartTime: "07:00", DefaultType: "Ride", DefaultCategory: "WORKOUT",
		},
		Sessions: []icu.PlanSessionDraft{{
			Date: "2026-07-28", Name: "Z2 HR-Control Waves",
			Desc: "- 60m 70% FTP", DescLocal: "- 60m 70%",
		}},
	},
})
```

`BuildPlanProposal` is pure: it matches intent sessions to existing events by `uid` or date+name, estimates load from `descLocal`/`desc`, and emits calendar operations with source hashes. Use `MarshalPlanProposal` / `ValidatePlanProposal` before applying through the CLI (`icu plan accept`).

### Workout execution analysis

```go
analysis := icu.AnalyzeWorkoutExecution(
	icu.WorkoutExecutionInputs{
		Activity:      &activity,
		Streams:       streams,
		Intervals:     &intervals,
		Events:        events,
		SportSettings: &sportSettings,
	},
	icu.WorkoutExecutionOptions{MatchWindowHours: 24},
)
```

Use `DecodeWorkoutDoc` and `ExpandWorkoutSteps` when you need to inspect or
pre-process a planned event's structured workout document directly.

### Power gap classification and virtual power fill

When a power meter dies mid-ride, device streams often keep writing **zero watts** while **cadence becomes null**. Use nullable stream preservation so null ≠ zero:

```go
streams, err := icu.PreserveNullableStreams(rawActivityStreams)
class := icu.ClassifyPowerSamples(icu.PowerGapInputs{
	Watts:    icu.NullableStream(streams, "watts"),
	Cadence:  icu.NullableStream(streams, "cadence"),
	Balance:  icu.NullableStream(streams, "left_right_balance"), // dual-sided PM death
	Speed:    icu.NullableStream(streams, "velocity_smooth"),
	Distance: icu.NullableStream(streams, "distance"),
	Time:     icu.NullableStream(streams, "time"),
})
// class.MeterDeathIndex / class.DeathSource ("left_right_balance" | "cadence" | "missing_run")
// Re-open a prior fill on the dead half only:
// streams = icu.MaskStreamsAsPowerMeterDeathFrom(streams, *class.MeterDeathIndex)
// Optional: resolve real outdoor weather (activity fields → free Open-Meteo fallbacks).
weather := icu.ResolveOutdoorWeather(httpClient, icu.OutdoorWeatherQuery{
	Lat: lat, Lon: lon, StartUTC: startUTC, DurationSec: elapsed,
	ActivityWindSpeed: activity.AverageWindSpeed, ActivityWindSpeedIsKmh: true,
	ActivityHeadwindPercent: activity.HeadwindPercent, ActivityTailwindPercent: activity.TailwindPercent,
	ActivityDeviceTempC: activity.AverageTemp, ActivityAvgAltitudeM: activity.AverageAltitude,
})
params := icu.PowerModelParams{ /* mass, Crr, eta, optional CdA */ }
aero := icu.PowerAeroInputs{}
_ = icu.ApplyOutdoorWeatherToAero(weather, &params, &aero)
headwind := icu.HeadwindSeriesFromHours(weather.Hours, headings, timeSecs, startUTC, n)
rho := icu.DensitySeriesFromHours(weather.Hours, altitude, timeSecs, startUTC, n, weather.MeanTempC, 0)

result := icu.EstimateAndFillPower(icu.PowerFillRequest{
	ActivityID:            activity.ID,
	Streams:               streams,
	CalibrateFromMeasured: true,
	Params:                params,
	Aero:                  aero,
	HeadwindMSSeries:      headwind,
	RhoSeries:             rho,
	FTP:                   activity.FTP,
	IncludeStreams:        true,
})
```

`ClassifyPowerSamples` labels each sample `measured`, `true_zero`, or `missing`. Only `missing` samples are estimated. Pass optional `left_right_balance` for dual-sided PM death detection: balance present while the meter is alive (real first-half power+RPM), then a long null L/R tail after the last present sample marks death (`DeathSource=left_right_balance`). Cadence freewheels mid-ride are ignored (end-anchored null cadence only). `DetectPowerMeterDeathIndex` / `MaskStreamsAsPowerMeterDeathFrom` reopen a prior fill on that second half without touching the measured first half. `EstimateAndFillPower` uses a Martin road-balance model with **dynamic** calibration from the measured segment. When `HeadwindMSSeries` / `RhoSeries` are provided, calibration and physics use those **per-sample** values so real weather wind is not baked into CdA as still air. Sample sources in output include `estimated`, `estimated_physics`, and `unfilled`.

The CLI resolves weather automatically; library callers should call `ResolveOutdoorWeather` (free Open-Meteo archive / forecast past / historical-forecast, no API key) or pass activity wind fields. Wind is never invented from fixed outdoor defaults. Stream `PUT`s performed by the CLI accept path update Intervals.icu only; other platforms (Strava, device clouds) keep their original files unless the athlete re-exports and re-uploads an Intervals-processed FIT.

Replay validation (required before trusting fills):

```go
bt := icu.BacktestPowerEstimate(icu.PowerBacktestRequest{
	Streams:               streams, // complete measured ride
	Params:                params,
	Aero:                  aero,
	HeadwindMSSeries:      headwind,
	RhoSeries:             rho,
	CalibrateFromMeasured: true,
	Mode:                  icu.PowerBacktestMaskSecondHalf,
})
// bt.Scores: pearsonR, spearmanRho, bias, residual MAD-z, robustRmse (outlier-aware), zScorePearsonR
// In-repo gates (tests): physics synthetic ≥0.95 r; outdoor-shaped fixture ≥0.80 r + bias/MAD-z bounds;
// known planted headwind must beat still-air. Live outdoor is corroboration only; CFD is out of scope.
```

Relevant exported analysis types:

- `AnalysisOptions`
- `CyclingAnalysis`
- `WellnessAnalysis`
- `CyclingAdaptationAnalysis`
- `TrainingPlanOptions`
- `TrainingPlanAnalysis`
- `TrainingPlanContext`
- `WorkoutExecutionInputs`
- `WorkoutExecutionOptions`
- `WorkoutExecutionAnalysis`
- `WorkoutDoc`
- `PlannedWorkoutStep`
- `NullableStreamData` / `NullableSeries` / `PreserveNullableStreams`
- `PowerGapInputs` / `PowerGapClassification` / `ClassifyPowerSamples`
- `DetectPowerMeterDeathIndex` / `DetectBalanceDeathIndex` / `DetectCadenceDeathIndex` / `MaskStreamsAsPowerMeterDeathFrom`
- `PowerFillRequest` / `PowerFillResult` / `EstimateAndFillPower`
- `PowerBacktestRequest` / `PowerBacktestResult` / `BacktestPowerEstimate`
- `OutdoorWeatherQuery` / `OutdoorWeatherResult` / `ResolveOutdoorWeather` / `ApplyOutdoorWeatherToAero`
- `HeadwindSeriesFromHours` / `DensitySeriesFromHours` / `HeadingSeriesFromLatLngs` / `MapCentroid`

See [docs/analysis.md](analysis.md) for the meaning of the major output sections.

## Using The Zepp Client

The `ZeppClient` is a separate client from `Client` because the Zepp API is
hosted on `api-mifit.huami.com` and uses its own auth flow. The flow is:

1. `ZeppLogin(email, password)` (or `ZeppLoginWithURLs` for tests) returns a
   `ZeppAuthResult` with `LoginToken`, `AppToken`, `UserID`, and
   `CountryCode`. The auth flow is two-step: an AES-CBC encrypted POST to
   `/v2/registrations/tokens` that returns a 303 redirect, then a form POST
   to `/v2/client/login` that returns the token bundle.
2. `NewZeppClientFromAuth(auth, ...)` constructs a `ZeppClient`.
3. Call `BandData`, `SleepDays`, `HeartRateSeries`, `HeartRateEndpoint`,
   `StressDays`, `SpO2Readings`, `PAIDays`, `HRVSDNNDays`, `HRVRMSSDDays`,
   `ReadinessDays`, `BodyBatteryDays`, `HealthSummaryDays`, `MoodDays`,
   `SkinTempDays`, `StressMinuteDays`, `RespiratoryRateDays`,
   `BloodPressureDays`, `BloodPressureUser`, `WeightRecords`, `ManualData`,
   `SecondHeartRateFiles`, `SpO2Windows`, `SportLoad`, `VO2Max`, `Workouts`,
   `Workout`, `UserInfo`, or `FetchV2Events` to fetch data. `FetchV2Events`
   is the low-level escape hatch for the watch-centric `/v2/users/me/events`
   stream on the dedicated Zepp events host (HRV, body battery, readiness,
   etc.). `Workouts` and `Workout`
   accept a sport name (`run`, `walking`, `ride`/`cycling`, `swimming`)
   resolved via `SportNameToSegment`. Exported URL builders (`V2EventsURL`,
   `WatchSportStatisticsURL`, `UserHeartRateURL`, `WeightRecordsURL`,
   `ManualDataURL`, `BloodPressureUserURL`, `SecondHeartRateFilesURL`,
   `SpO2WindowsURL`, `SportHistoryURL`, `SportDetailURL`) are available for
   consumers that need to construct signed requests manually.

To keep a stable installation identity, call
`ZeppLoginSession(email, password, ZeppLoginOptions{DeviceID: id})`, where
`id` is the saved `DeviceID`.
An empty `DeviceID` generates a UUID. Save the returned `DeviceID` for the
next explicit password login and pass `session.ZeppAuthResult` to
`NewZeppClientFromAuth`. For custom auth endpoints, supply both `TokensURL`
and `LoginURL`. A password login may displace another session.
[Zepp session analysis](zepp-session.md).

`ZeppWebLogin(email, password, baseURL)` is the web login the CLI uses by
default. It returns the same `ZeppAuthResult` from the web registration and
session endpoints. An empty `baseURL` selects the Huami passport and account
hosts. A custom HTTPS or loopback base replaces both hosts for tests or
proxies. It uses the web client's device identifier.
`ZeppLogin` / `ZeppLoginSession` remain the Android password login; the CLI
exposes them only as `icu zepp login --android-unsafe`, which can sign out
the phone Zepp app. [Zepp web login evidence and mock](zepp-session.md).

   **HRV.** `SleepHRVDays` / `DecodeSleepHRV` read Zepp nightly HRV
   (readiness sleepHRV): readiness/watch_score `value.sleepHRV` in ms, the
   value the Zepp app shows (not documented as RMSSD). `wellness sync` writes
   only this value. `HRVRMSSDDays` returns the mean of the night's
   `value.samples[].hrv`; `wellness sync` never writes it and shows it only as
   an `info:` line in the dry run for days without readiness sleepHRV.
   `hrv_sdnn` may come back empty and HybridCharge (`Charge`/`insight_data`)
   carries no HRV. 0 and 255 are never readings (255 = not measured).
   Sources: lingcang728/ZeppBridge @1012a00
   `src-tauri/crates/core/src/normalizer/band_items.rs` L614-L624 (sleepHRV as
   a separate `sleep_hrv` metric, 1-254, 255 = not measured),
   `normalizer/official.rs` L8 (ZeppBridge does not write sleepHrv into HRV
   columns; this CLI writes it to intervals.icu `hrv` by choice) and
   `normalizer/metrics.rs` L111-L145 (HRVRMSSD samples shape);
   m4ary/zepp-health-cli @a466dfa `zepp_health.py` L703-L704 (preset event
   type names only); plus the structure of a real redacted response kept with
   synthetic values in `testdata/zepp/real_shape/`.

   **V2 object payloads.** Some `/v2/users/me/events` presets carry `value` as
   an object, not a scalar. The anonymized real-shape fixtures and a check
   verified 2026-11-26 confirm this for readiness/watch_score
   (`value.sleepHRV`, `rdnsScore`, `hrvScore`, …), Charge/insight_data
   (`value.samples[]`), Charge/real_data (body battery `samples[]` with
   `total`/`mental`/`physical`/`status`/`jsonExtra`), DailyHealth/summary
   (`samples[]` with `totalSteps`/`totalCalories`/…), Charge/stress_data
   (`samples[]` with `s`/`u`/`stressInfo`/`minuteOfDay`) and
   RespiratoryRate/real_data (`measurements` base64, `timeZone`): the
   decoders keep the full object under `extra.value` and report
   `score`/`level`/`value`/`stress`/`rate` as 0 — the CLI never invents a
   scalar from an object. HRV RMSSD/sdnn object payloads are
   handled (mean of valid samples); HybridCharge/readiness object payloads
   are kept raw.

   **Sleep stages.** `BandDataSleep.Stages[]` carries the raw `mode`
   (minutes-since-midnight `start`/`stop` plus `startEpoch`/`endEpoch`) and a
   derived `modeLabel` via `SleepStageModeLabel`: `4` = light, `5` = deep,
   `7` = awake, `8` = REM, anything else = `"unknown"`. The label is
   best-effort and not part of the wire format; the raw mode is always
   available. `startEpoch`/`endEpoch` are anchored to the day's midnight
   for the stages before the first midnight wrap and to the next day's
   midnight for stages after it (stop < start marks a wrap), so epochs are
   contiguous across the night. Verified 2026-11-26.

   **Health summary.** `HealthSummaryDays` returns the day's `timestamp`,
   `date` and `extra` for each `DailyHealth/summary` event. The real shape
   carries `value` as an object (`samples[]` with `totalSteps`/
   `totalCalories`/`totalBurningDuration`/`stepGoal`/`calorieGoal`/
   `burningDurationGoal`/`hyroxCount`/`dateString`), so no scalar `value` is
   available: the record keeps `value: 0` and the full payload stays under
   `extra.value` (verified 2026-11-26 and pinned by the anonymized
   real-shape fixture).

   **Heart rate (app source).** `HeartRateEndpoint` calls
   `/users/{id}/heartRate` on the regional data host. The endpoint returns
   one flat item per 7-day window (`type`, `generatedTime` in epoch seconds,
   `deviceSource`, `timeZone`, `heartRateData` base64, `deviceId`), not
   per-day items with timestamp+value. The CLI stamps the item at
   `generatedTime * 1000` and keeps the base64 payload in `extra`; the
   per-minute heart-rate series is not decoded (the payload format is not
   documented).

   **Second heart rate.** `SecondHeartRateFiles` returns the COS file index
   from `/users/me/fileInfo/events` (`Timestamp`, `Date`, `URL`, `Extra`). The
   per-second blobs are not downloaded or parsed: the blob format is not
   documented anywhere in the repo or in prior plans, and it is not invented
   here. The library keeps the raw `URL` for programmatic callers that fetch
   blobs themselves; the CLI redacts it (userinfo, query and fragment
   stripped) in its output because the URL may carry a temporary signature.

```go
import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	icu "github.com/Thejuampi/icu"
)

func main() {
	auth, err := icu.ZeppLogin(os.Getenv("ZEPP_EMAIL"), os.Getenv("ZEPP_PASSWORD"))
	if err != nil {
		panic(err)
	}

	client := icu.NewZeppClientFromAuth(auth, icu.WithZeppCountryCode(auth.CountryCode))

	ctx := context.Background()
	days, err := client.BandData(ctx, "2026-05-01", "2026-05-07")
	if err != nil {
		panic(err)
	}

	for _, d := range days {
		// SummaryRaw is the base64-packed "summary" blob from Zepp;
		// Summary is the decoded version with stp/slp typed structs.
		fmt.Println(d.Date, d.Summary.Steps.Total, d.Summary.Sleep.DeepMinutes)
	}

	// Per-day SpO2 and V2 wellness events come from the Zepp events host.
	spo2, err := client.SpO2Readings(ctx, "2026-05-01", "2026-05-07")
	if err != nil {
		panic(err)
	}

	for _, r := range spo2 {
		b, _ := json.Marshal(r)
		fmt.Println(string(b))
	}
}
```

### Regional hosts

`api-mifit.huami.com` is the global data host. Zepp routes CN users to
`api-mifit-cn.huami.com` and a list of EU country codes to
`api-mifit-de.huami.com`. `WithZeppCountryCode` picks the right host for you;
otherwise the client derives it from `auth.CountryCode`. `WithZeppBaseURL` and
`WithZeppEventsURL` exist for tests and self-hosted proxies.

### Decoded vs raw payloads

For binary data, the client returns both the raw form Zepp sends and the
decoded typed form so downstream code can do whichever is convenient:

- `BandDataDay.SummaryRaw` (`json.RawMessage`): the base64-decoded JSON that
  was packed inside `summary`. `BandDataDay.Summary` is the typed
  `BandDataSummary` parsed from it.
- `BandDataDay.DataHRRaw` (`[]byte`): the raw `data_hr` bytes (one unsigned byte per minute).
  `BandDataDay.HeartRate` is the slice of `BandDataHeartPoint` decoded from it.
- `WorkoutDetail.HRSeries` / `PaceSeries` / `AltSeries` / `PowerSeries` /
  `StepSeries` are decoded from Zepp's delta-encoded 2-byte shorts back into
  absolute values. The first short is absolute, each subsequent short is the
  signed delta from the previous one. The cumulative sum reconstructs the
  absolute series. An empty detail is returned as an error naming the trackid
  and source.
- `WorkoutDetail.HRSamples` (`[]ZeppHRSample`: `OffsetSec`, `EpochSec`,
  `BPM`) is the per-second heart rate decoded from the detail `heart_rate`
  field (`dt,dhr;...` deltas, first pair absolute, empty `dt` = 1 s). A
  malformed pair or an offset past 48 h is `ErrZeppWorkoutHeartRate`. A
  sample outside 20-250 bpm (`ZeppMinValidBPM` / `ZeppMaxValidBPM`,
  including 0) is dropped: the offset still accumulates, so later samples
  keep their times, and the count is `DroppedHRSamples` (`droppedSamples`).
  If every sample is dropped, the error is `ErrZeppWorkoutNoValidHR`. The
  series is capped at 86400 kept samples.
- `EncodeZeppWorkoutFIT(&detail)` encodes `HRSamples` as a FIT activity
  (file_id, events, records, lap, session, activity; header and file CRC)
  and returns the bytes plus a `FITSummary` (including `DroppedSamples`
  copied from the detail). `ZeppFITSport` maps sportType 10 to cycling /
  indoor_cycling and everything else to generic. An empty series is
  `ErrZeppFITNoSamples`. `(*ZeppClient).WorkoutSportType` reads a
  workout's sportType from the history (the detail has none).

### V2 wellness events

`FetchV2Events` returns raw bytes from `/v2/users/me/events`. Use
`DecodeV2Events` to normalize them, or call `V2EventPresets` /
`V2EventPresetByName` to look up supported presets:

```go
preset, ok := icu.V2EventPresetByName("body-battery")
if !ok {
    panic("unknown preset")
}

raw, err := client.FetchV2Events(ctx, preset, "2026-06-01", "2026-06-07")
if err != nil {
    panic(err)
}

events, err := icu.DecodeV2Events(raw)
if err != nil {
    panic(err)
}
```

The generic CLI command `icu zepp events --preset <name>` uses the same
primitives. Dedicated commands (`hrv`, `readiness`, etc.) add type-specific
decoding on top.

### BioCharge / HybridCharge

Zepp 10.4.0+ calculates **BioCharge** (renamed to **HybridCharge**) on-device
from sleep, stress, PAI, and workout history. The public HTTP API does not
return the score itself, so the CLI exposes the raw inputs the score is
derived from. To compute BioCharge in your analysis agent, combine `sleep`
(deep/light/REM minutes), `stress` (relax%/normal%/medium%/high%), `pai`
(daily PAI), and `workouts` (HR zones and duration). The exact weighting is
documented only inside the Zepp mobile app and changes between releases; this
library does not implement the proprietary formula.

### Error sentinels

`ErrZeppNotAuthenticated` is returned when `BandData`/`SleepDays`/etc. are
called without `AppToken` and `UserID` set. Use `errors.Is(err,
icu.ErrZeppNotAuthenticated)` to detect it.

`ErrZeppUnknownSport` is returned by `Workouts` and `Workout` when the
requested sport is not supported by `SportNameToSegment`.

## Testing Patterns

The repo itself uses:

- `httptest.NewServer` for HTTP-client tests
- `WithBaseURL`, `WithHTTPClient`, `WithZeppBaseURL`, and `WithZeppEventsURL`
  to redirect the client into test servers
- `ZeppLoginWithURLs(tokensURL, loginURL, email, password)` to drive the
  auth flow against mock servers
- `bytes.Buffer` for output-writer tests

That is the recommended pattern for consumers extending or embedding the package in their own tests.
