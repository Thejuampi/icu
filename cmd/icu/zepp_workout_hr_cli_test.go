package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	icu "github.com/Thejuampi/icu"
)

// Synthetic history + real-shape detail (distance as a string, heart_rate
// delta pairs); the trackid is a small synthetic number.
func newWorkoutHRMock() *zeppMockServer {
	return newZeppMockServer(func(req zeppMockRequest) (int, string) {
		switch req.Path {
		case "/v1/sport/run/history.json":
			return http.StatusOK, `{"code":1,"data":{"next":-1,"summary":[{"trackid":"4242","type":10,"source":"synthetic.source"}]}}`
		case "/v1/sport/run/detail.json":
			if !strings.Contains(req.Query, "source=synthetic.source") {
				return http.StatusOK, `{"code":1,"data":{}}`
			}

			return http.StatusOK, `{"code":1,"data":{"trackid":4242,"distance":"0","heart_rate":"0,95;,1;2,-1"}}`
		}

		return http.StatusNotFound, err404CLI
	})
}

func runZeppWorkoutCLI(t *testing.T, flags map[string]string) (string, string, error) {
	t.Helper()

	registry := NewCommandRegistry()
	registerZeppCommands(registry)
	cmd, _ := registry.Lookup("zepp", "workout")

	var stdout, stderr bytes.Buffer
	err := cmd.Run([]string{"4242"}, flags, nil, &stdout, &stderr)

	return stdout.String(), stderr.String(), err
}

func TestZeppWorkoutHRSeriesJSONAndCSV(t *testing.T) {
	withZeppTestEnv(t)
	srv := newWorkoutHRMock()
	defer srv.Close()
	t.Setenv("ZEPP_BASE_URL", srv.URL())

	out, _, err := runZeppWorkoutCLI(t, map[string]string{zeppHRSeriesFlag: "json"})
	if err != nil {
		t.Fatalf("json: %v", err)
	}

	var samples []icu.ZeppHRSample
	if err := json.Unmarshal([]byte(out), &samples); err != nil || len(samples) != 3 || samples[2] != (icu.ZeppHRSample{OffsetSec: 3, EpochSec: 4245, BPM: 95}) {
		t.Fatalf("json samples = %+v (err %v) from %q", samples, err, out)
	}

	out, _, err = runZeppWorkoutCLI(t, map[string]string{zeppHRSeriesFlag: "csv"})
	if want := "offset_sec,epoch_sec,bpm\n0,4242,95\n1,4243,96\n3,4245,95\n"; err != nil || out != want {
		t.Fatalf("csv = %q (err %v), want %q", out, err, want)
	}

	out, _, err = runZeppWorkoutCLI(t, map[string]string{})
	if err != nil || !strings.Contains(out, `"hrSamples"`) {
		t.Fatalf("detail = %q (err %v), want hrSamples", out, err)
	}
}

func TestZeppWorkoutHRSeriesEmptyPrintsNote(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if err := writeZeppHRSeries(&stdout, &stderr, zeppHRSeriesJSON, nil); err != nil {
		t.Fatalf("write: %v", err)
	}

	if strings.TrimSpace(stdout.String()) != "[]" || !strings.Contains(stderr.String(), "no heart_rate samples") {
		t.Fatalf("stdout %q stderr %q", stdout.String(), stderr.String())
	}

	stdout.Reset()
	if err := writeZeppHRSeries(&stdout, &stderr, zeppHRSeriesCSV, nil); err != nil || stdout.String() != "offset_sec,epoch_sec,bpm\n" {
		t.Fatalf("csv %q err %v", stdout.String(), err)
	}
}

func TestZeppWorkoutHRSeriesRejectsBadFormat(t *testing.T) {
	withZeppTestEnv(t)

	if _, _, err := runZeppWorkoutCLI(t, map[string]string{zeppHRSeriesFlag: "xml"}); !errors.Is(err, errInvalidValue) {
		t.Fatalf("xml err = %v, want errInvalidValue", err)
	}

	if _, _, err := runZeppWorkoutCLI(t, map[string]string{zeppHRSeriesFlag: " "}); !errors.Is(err, errMissingRequired) {
		t.Fatalf("blank err = %v, want errMissingRequired", err)
	}
}

func TestZeppWorkoutHRSeriesFlagIsInUsage(t *testing.T) {
	t.Parallel()

	if !usageFlags(zeppWorkoutCommand().Usage)[zeppHRSeriesFlag] {
		t.Fatalf("usage %q does not document --%s", zeppWorkoutCommand().Usage, zeppHRSeriesFlag)
	}
}

type failingWriter struct{}

var errWriteFailed = errors.New("write failed")

func (failingWriter) Write([]byte) (int, error) { return 0, errWriteFailed }

func TestZeppWorkoutHRSeriesCSVWriteError(t *testing.T) {
	t.Parallel()

	err := writeZeppHRSeries(failingWriter{}, &bytes.Buffer{}, zeppHRSeriesCSV, []icu.ZeppHRSample{{BPM: 90}})
	if !errors.Is(err, errWriteFailed) {
		t.Fatalf("err = %v, want errWriteFailed", err)
	}
}
