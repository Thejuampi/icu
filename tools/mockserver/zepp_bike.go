package main

import (
	"strconv"
	"strings"
	"time"
)

// Synthetic stationary-bike workout in the real detail shape: `distance` is
// a string and the HR series is the `heart_rate` field ("dt,dhr;..." deltas,
// an empty dt means 1 s). All values are generated; none come from a real
// account.
const (
	mockBikeSportType  = 10
	mockBikeDurationS  = 45 * 60
	mockBikeBaseHR     = 95
	mockBikeHRAmp      = 55
	mockBikeRampS      = 600
	mockBikeEveryN     = 7
	mockBikeDistanceKm = "0"
)

// mockBikeStart is the synthetic bike workout start (and trackid): Dec 1,
// 14:15:25 UTC, a day without a synthetic run.
func mockBikeStart() time.Time {
	return time.Date(2026, 12, 1, 14, 15, 25, 0, time.UTC)
}

func mockBikeTrackID() string {
	return strconv.FormatInt(mockBikeStart().Unix(), 10)
}

// mockBikeHR is the synthetic HR at second t: a ramp to a plateau.
func mockBikeHR(t int) int {
	if t >= mockBikeRampS {
		return mockBikeBaseHR + mockBikeHRAmp
	}

	return mockBikeBaseHR + mockBikeHRAmp*t/mockBikeRampS
}

// mockBikeHeartRate builds the delta-encoded `heart_rate` string. Every
// mockBikeEveryN-th sample skips a second (dt=2) to mirror the sparse real
// series; the other pairs use the empty-dt form.
func mockBikeHeartRate() string {
	var b strings.Builder

	prevT, prevHR := 0, 0

	for t, n := 0, 0; t <= mockBikeDurationS; n++ {
		hr := mockBikeHR(t)
		dt := t - prevT
		if n == 0 {
			b.WriteString("0," + strconv.Itoa(hr))
		} else {
			b.WriteString(";")
			if dt != 1 {
				b.WriteString(strconv.Itoa(dt))
			}
			b.WriteString("," + strconv.Itoa(hr-prevHR))
		}

		prevT, prevHR = t, hr
		if n%mockBikeEveryN == mockBikeEveryN-1 {
			t += 2
		} else {
			t++
		}
	}

	return b.String()
}

// mockBikeSummary is the history item of the synthetic bike workout.
func mockBikeSummary() map[string]any {
	start := mockBikeStart().Unix()

	return map[string]any{
		"trackid":        mockBikeTrackID(),
		"dis":            mockBikeDistanceKm,
		"calorie":        "410",
		"end_time":       strconv.FormatInt(start+mockBikeDurationS, 10),
		"run_time":       strconv.Itoa(mockBikeDurationS),
		"avg_pace":       "0",
		"avg_heart_rate": "142",
		"type":           mockBikeSportType,
		"source":         mockWorkoutSource,
	}
}

// mockBikeDetail is the real-shape detail data of the synthetic bike workout.
func mockBikeDetail() map[string]any {
	trackSec := mockBikeStart().Unix()

	return map[string]any{
		"trackid":            trackSec,
		"source":             mockWorkoutSource,
		"distance":           mockBikeDistanceKm,
		"heart_rate":         mockBikeHeartRate(),
		"time":               "",
		"longitude_latitude": "",
		"altitude":           "",
		"pace":               "",
		"gait":               "",
		"version":            1,
	}
}

// mockBikeGapStart is a short synthetic bike workout whose heart_rate
// series has 0-bpm gaps at the start, middle and end (Dec 2 2026 15:00 UTC).
func mockBikeGapStart() time.Time {
	return time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)
}

func mockBikeGapTrackID() string {
	return strconv.FormatInt(mockBikeGapStart().Unix(), 10)
}

// mockBikeGapHeartRate is "0, 95, 0, 97, 0, 98, 0" at seconds 0,1,2,3,5,6,7
// (a 2 s gap before the last 0-spike). 4 samples are dropped, 3 are kept.
func mockBikeGapHeartRate() string {
	return "0,0;,95;,-95;,97;2,-97;,98;,-98"
}

func mockBikeGapSummary() map[string]any {
	start := mockBikeGapStart().Unix()

	return map[string]any{
		"trackid":        mockBikeGapTrackID(),
		"dis":            mockBikeDistanceKm,
		"calorie":        "40",
		"end_time":       strconv.FormatInt(start+7, 10),
		"run_time":       "7",
		"avg_pace":       "0",
		"avg_heart_rate": "97",
		"type":           mockBikeSportType,
		"source":         mockWorkoutSource,
	}
}

func mockBikeGapDetail() map[string]any {
	trackSec := mockBikeGapStart().Unix()

	return map[string]any{
		"trackid":            trackSec,
		"source":             mockWorkoutSource,
		"distance":           mockBikeDistanceKm,
		"heart_rate":         mockBikeGapHeartRate(),
		"time":               "",
		"longitude_latitude": "",
		"altitude":           "",
		"pace":               "",
		"gait":               "",
		"version":            1,
	}
}
