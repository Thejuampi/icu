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

	*d = zeppDistance(math.Round(v))

	return nil
}

// zeppMaxHRSamples caps the decoded series (24 h at 1 Hz).
const zeppMaxHRSamples = 86400

// parseZeppHeartRate decodes the detail `heart_rate` series used by the
// public Zepp workout exporters: "dt,dhr;dt,dhr;..." where both values are
// deltas from the previous pair (the first pair is absolute) and an empty dt
// means 1 second. start is the workout start in UNIX seconds (the trackid).
func parseZeppHeartRate(series string, start int64) ([]ZeppHRSample, error) {
	series = strings.TrimSpace(series)
	if series == "" {
		return nil, nil
	}

	var (
		out    []ZeppHRSample
		offset int
		bpm    int
	)

	for index, pair := range strings.Split(series, ";") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}

		dtText, hrText, ok := strings.Cut(pair, ",")
		if !ok {
			return nil, fmt.Errorf("%w: pair %d has no comma", ErrZeppWorkoutHeartRate, index+1)
		}

		dt := 1
		if strings.TrimSpace(dtText) != "" {
			v, err := strconv.Atoi(strings.TrimSpace(dtText))
			if err != nil || v < 0 {
				return nil, fmt.Errorf("%w: pair %d has a bad time delta", ErrZeppWorkoutHeartRate, index+1)
			}

			dt = v
		}

		dhr, err := strconv.Atoi(strings.TrimSpace(hrText))
		if err != nil {
			return nil, fmt.Errorf("%w: pair %d has a bad heart-rate delta", ErrZeppWorkoutHeartRate, index+1)
		}

		offset += dt
		bpm += dhr

		if len(out) >= zeppMaxHRSamples {
			return nil, fmt.Errorf("%w: more than %d samples", ErrZeppWorkoutHeartRate, zeppMaxHRSamples)
		}

		out = append(out, ZeppHRSample{OffsetSec: offset, EpochSec: start + int64(offset), BPM: bpm})
	}

	return out, nil
}
