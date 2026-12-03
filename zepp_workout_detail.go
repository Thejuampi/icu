package icu

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

var (
	// ErrZeppWorkoutDistance reports a workout detail `distance` that is
	// neither a JSON number nor a numeric string.
	ErrZeppWorkoutDistance = errors.New("zepp workout detail: data.distance is not a number")
	// ErrZeppWorkoutHeartRate reports a malformed `heart_rate` series.
	ErrZeppWorkoutHeartRate = errors.New("zepp workout detail: data.heart_rate is malformed")
	// ErrZeppWorkoutNoValidHR reports a series whose every sample was
	// outside 20-250 bpm (including 0) and was dropped.
	ErrZeppWorkoutNoValidHR = errors.New("zepp workout detail: no valid heart_rate samples remain")
)

// ZeppHRSample is one heart-rate reading of a workout: seconds since the
// workout start, the UNIX time in seconds and the beats per minute.
type ZeppHRSample struct {
	OffsetSec int   `json:"offsetSec"`
	EpochSec  int64 `json:"epochSec"`
	BPM       int   `json:"bpm"`
}

// zeppDistance decodes the detail `distance`, which the backend sends as a
// JSON number or as a string. A numeric string is accepted. Absent, null,
// or an empty or whitespace-only string means unknown (0). A non-numeric
// string is a clear error (the value is not echoed). There is no evidence
// in the mock, the docs, or the public workout exporter that this field is
// a series or array, so those forms stay a non-numeric error.
type zeppDistance int

func (d *zeppDistance) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*d = 0

		return nil
	}

	text := string(b)
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return fmt.Errorf("%w: %w", ErrZeppWorkoutDistance, err)
		}

		text = strings.TrimSpace(s)
		if text == "" {
			*d = 0

			return nil
		}
	}

	v, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > math.MaxInt32 {
		return fmt.Errorf("%w: got a non-numeric value (%d chars)", ErrZeppWorkoutDistance, len(text))
	}

	if v < 0 {
		return fmt.Errorf("%w: got a negative value", ErrZeppWorkoutDistance)
	}

	*d = zeppDistance(math.Round(v))

	return nil
}

const (
	// zeppMaxHRSamples caps the decoded series (24 h at 1 Hz).
	zeppMaxHRSamples = 86400
	// zeppMaxWorkoutOffsetSec caps the cumulative time offset of the
	// series (48 h); a time delta past it is rejected, which also keeps
	// start+offset from overflowing.
	zeppMaxWorkoutOffsetSec = 2 * 86400
	// ZeppMinValidBPM and ZeppMaxValidBPM bound a decoded heart-rate
	// sample. A sample outside [20, 250] bpm (including 0) is dropped;
	// the offset still accumulates so later samples keep their times.
	// The series is an error only when no valid sample remains.
	ZeppMinValidBPM = 20
	ZeppMaxValidBPM = 250
	// zeppMaxStartSec keeps start+offset far from int64 overflow (year
	// 9999 in UNIX seconds).
	zeppMaxStartSec = int64(253402300799)
)

// parseZeppHeartRate decodes the detail `heart_rate` series used by the
// public Zepp workout exporters: "dt,dhr;dt,dhr;..." where both values are
// deltas from the previous pair (the first pair is absolute) and an empty dt
// means 1 second. start is the workout start in UNIX seconds (the trackid).
func parseZeppHeartRate(series string, start int64) ([]ZeppHRSample, int, error) {
	series = strings.TrimSpace(series)
	if series == "" {
		return nil, 0, nil
	}

	if start < 0 || start > zeppMaxStartSec {
		return nil, 0, fmt.Errorf("%w: workout start is out of range", ErrZeppWorkoutHeartRate)
	}

	var (
		out     []ZeppHRSample
		offset  int
		bpm     int
		dropped int
		pairs   int
	)

	for index, pair := range strings.Split(series, ";") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}

		dtText, hrText, ok := strings.Cut(pair, ",")
		if !ok {
			return nil, 0, fmt.Errorf("%w: pair %d has no comma", ErrZeppWorkoutHeartRate, index+1)
		}

		dt := 1
		if strings.TrimSpace(dtText) != "" {
			v, err := strconv.Atoi(strings.TrimSpace(dtText))
			if err != nil || v < 0 {
				return nil, 0, fmt.Errorf("%w: pair %d has a bad time delta", ErrZeppWorkoutHeartRate, index+1)
			}

			dt = v
		}

		if dt > zeppMaxWorkoutOffsetSec-offset {
			return nil, 0, fmt.Errorf("%w: pair %d time delta runs past %d s", ErrZeppWorkoutHeartRate, index+1, zeppMaxWorkoutOffsetSec)
		}

		dhr, err := strconv.Atoi(strings.TrimSpace(hrText))
		if err != nil {
			return nil, 0, fmt.Errorf("%w: pair %d has a bad heart-rate delta", ErrZeppWorkoutHeartRate, index+1)
		}

		offset += dt
		bpm += dhr
		pairs++

		if bpm < ZeppMinValidBPM || bpm > ZeppMaxValidBPM {
			dropped++

			continue
		}

		if len(out) >= zeppMaxHRSamples {
			return nil, dropped, fmt.Errorf("%w: more than %d samples", ErrZeppWorkoutHeartRate, zeppMaxHRSamples)
		}

		out = append(out, ZeppHRSample{OffsetSec: offset, EpochSec: start + int64(offset), BPM: bpm})
	}

	if pairs > 0 && len(out) == 0 {
		return nil, dropped, ErrZeppWorkoutNoValidHR
	}

	return out, dropped, nil
}
