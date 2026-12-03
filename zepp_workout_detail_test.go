package icu_test

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Thejuampi/icu"
)

// Synthetic workout detail fixtures: the trackid is a small number, not a
// real workout id.
const (
	workoutDetailTrackID = "4242"
	workoutDetailSource  = "synthetic.source"
)

func workoutDetailServer(t *testing.T, data string) *icu.ZeppClient {
	t.Helper()

	srv := newZeppTestServer(func(record zeppRequestRecord) (int, string) {
		if record.Path != "/v1/sport/run/detail.json" {
			return http.StatusNotFound, err404
		}

		return http.StatusOK, `{"code":1,"message":"success","data":{"trackid":` + workoutDetailTrackID + `,"source":"` + workoutDetailSource + `",` + data + `}}`
	})
	t.Cleanup(srv.Close)

	return newTestZeppClient(srv)
}

func TestZeppWorkoutDistanceAcceptsNumberAndNumericString(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		data string
		want int
	}{
		"number":         {`"distance":12000`, 12000},
		"numeric string": {`"distance":"12000"`, 12000},
		"padded string":  {`"distance":" 750 "`, 750},
		"decimal string": {`"distance":"12000.6"`, 12001},
		"null":           {`"distance":null`, 0},
		"absent":         {`"heart_rate":""`, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			detail, err := workoutDetailServer(t, tc.data).WorkoutWithSource(t.Context(), workoutDetailTrackID, workoutDetailSource)
			if err != nil {
				t.Fatalf("WorkoutWithSource: %v", err)
			}

			if detail.Distance != tc.want {
				t.Fatalf("distance = %d, want %d", detail.Distance, tc.want)
			}
		})
	}
}

func TestZeppWorkoutDistanceRejectsEmptyOrNonNumericString(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		data, want string
	}{
		"empty":       {`"distance":""`, "empty string"},
		"blank":       {`"distance":"   "`, "empty string"},
		"non-numeric": {`"distance":"far"`, "non-numeric value (3 chars)"},
		"series":      {`"distance":"1,2;3,4"`, "non-numeric value (7 chars)"},
		"object":      {`"distance":{"m":1}`, "non-numeric value"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := workoutDetailServer(t, tc.data).WorkoutWithSource(t.Context(), workoutDetailTrackID, workoutDetailSource)
			if !errors.Is(err, icu.ErrZeppWorkoutDistance) {
				t.Fatalf("err = %v, want ErrZeppWorkoutDistance", err)
			}

			if !strings.Contains(err.Error(), "data.distance") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %q, want data.distance and %q", err, tc.want)
			}

			if strings.Contains(err.Error(), "far") || strings.Contains(err.Error(), "1,2;3,4") {
				t.Fatalf("err %q echoes the raw value", err)
			}
		})
	}
}

func TestZeppWorkoutHeartRateSeriesDecodesDeltaPairs(t *testing.T) {
	t.Parallel()

	// First pair absolute; empty dt = 1 s; dt=2 skips a second.
	detail, err := workoutDetailServer(t, `"distance":"0","heart_rate":"0,95;,1;2,-1;,3;"`).
		WorkoutWithSource(t.Context(), workoutDetailTrackID, workoutDetailSource)
	if err != nil {
		t.Fatalf("WorkoutWithSource: %v", err)
	}

	want := []icu.ZeppHRSample{
		{OffsetSec: 0, EpochSec: 4242, BPM: 95},
		{OffsetSec: 1, EpochSec: 4243, BPM: 96},
		{OffsetSec: 3, EpochSec: 4245, BPM: 95},
		{OffsetSec: 4, EpochSec: 4246, BPM: 98},
	}
	if len(detail.HRSamples) != len(want) {
		t.Fatalf("samples = %+v, want %+v", detail.HRSamples, want)
	}

	for i := range want {
		if detail.HRSamples[i] != want[i] {
			t.Fatalf("sample %d = %+v, want %+v", i, detail.HRSamples[i], want[i])
		}
	}
}

func TestZeppWorkoutHeartRateSeriesUsesStartTimeWhenPresent(t *testing.T) {
	t.Parallel()

	detail, err := workoutDetailServer(t, `"startTime":100,"heart_rate":"5,120"`).
		WorkoutWithSource(t.Context(), workoutDetailTrackID, workoutDetailSource)
	if err != nil {
		t.Fatalf("WorkoutWithSource: %v", err)
	}

	if len(detail.HRSamples) != 1 || detail.HRSamples[0] != (icu.ZeppHRSample{OffsetSec: 5, EpochSec: 105, BPM: 120}) {
		t.Fatalf("samples = %+v", detail.HRSamples)
	}
}

func TestZeppWorkoutHeartRateSeriesRejectsMalformedPairs(t *testing.T) {
	t.Parallel()

	for name, series := range map[string]string{
		"no comma":    "0,95;12",
		"bad dt":      "0,95;x,1",
		"negative dt": "0,95;-1,1",
		"bad hr":      "0,95;1,y",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := workoutDetailServer(t, `"heart_rate":"`+series+`"`).
				WorkoutWithSource(t.Context(), workoutDetailTrackID, workoutDetailSource)
			if !errors.Is(err, icu.ErrZeppWorkoutHeartRate) || !strings.Contains(err.Error(), "pair 2") {
				t.Fatalf("err = %v, want ErrZeppWorkoutHeartRate at pair 2", err)
			}
		})
	}
}

func TestZeppWorkoutHeartRateSeriesIsCapped(t *testing.T) {
	t.Parallel()

	series := "0,90" + strings.Repeat(";,0", 86400)

	_, err := workoutDetailServer(t, `"heart_rate":"`+series+`"`).
		WorkoutWithSource(t.Context(), workoutDetailTrackID, workoutDetailSource)
	if !errors.Is(err, icu.ErrZeppWorkoutHeartRate) || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("err = %v, want the sample cap error", err)
	}
}
