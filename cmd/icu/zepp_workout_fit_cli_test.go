package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	icu "github.com/Thejuampi/icu"
)

// newWorkoutFITMock serves a synthetic history (type historyType) and a
// real-shape detail for a computed 2030 trackid. heartRate "" gives a
// detail without samples; historyStatus != 200 fails every history call
// (use --source so only the sport-type lookup reads the history).
func newWorkoutFITMock(t *testing.T, historyType int, heartRate string, historyStatus int) string {
	t.Helper()

	trackID := strconv.FormatInt(time.Date(2030, 2, 1, 12, 0, 0, 0, time.UTC).Unix(), 10)
	srv := newZeppMockServer(func(req zeppMockRequest) (int, string) {
		switch req.Path {
		case "/v1/sport/run/history.json":
			if historyStatus != http.StatusOK {
				return historyStatus, `{}`
			}

			return http.StatusOK, `{"code":1,"data":{"next":-1,"summary":[{"trackid":"` + trackID + `","type":` + strconv.Itoa(historyType) + `,"source":"synthetic.source"}]}}`
		case "/v1/sport/run/detail.json":
			return http.StatusOK, `{"code":1,"data":{"trackid":` + trackID + `,"distance":"","heart_rate":"` + heartRate + `"}}`
		}

		return http.StatusNotFound, err404CLI
	})
	t.Cleanup(srv.Close)
	t.Setenv("ZEPP_BASE_URL", srv.URL())

	return trackID
}

func runZeppWorkoutFIT(t *testing.T, trackID string, flags map[string]string) (string, string, error) {
	t.Helper()

	registry := NewCommandRegistry()
	registerZeppCommands(registry)
	cmd, _ := registry.Lookup("zepp", "workout")

	var stdout, stderr bytes.Buffer
	err := cmd.Run([]string{trackID}, flags, nil, &stdout, &stderr)

	return stdout.String(), stderr.String(), err
}

func TestZeppWorkoutFITWritesFileAndSummary(t *testing.T) {
	withZeppTestEnv(t)
	trackID := newWorkoutFITMock(t, 10, "0,95;,1;2,-1", http.StatusOK)
	path := filepath.Join(t.TempDir(), "out.fit")

	out, _, err := runZeppWorkoutFIT(t, trackID, map[string]string{zeppFITFlag: path})
	if err != nil {
		t.Fatalf("fit: %v", err)
	}

	var got zeppFITOutput
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("summary %q: %v", out, err)
	}

	if got.SportType != 10 || got.SportName != "cycling" || got.SubSport != "indoor_cycling" || got.Records != 3 || got.ElapsedSec != 3 || got.Path != path {
		t.Fatalf("summary = %+v", got)
	}

	data, err := os.ReadFile(path)
	if err != nil || len(data) != got.Bytes || string(data[8:12]) != ".FIT" {
		t.Fatalf("file: %d bytes err %v, want %d", len(data), err, got.Bytes)
	}

	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}

	// Never overwrites.
	if _, _, err := runZeppWorkoutFIT(t, trackID, map[string]string{zeppFITFlag: path}); !errors.Is(err, errFITExists) {
		t.Fatalf("second run err = %v, want errFITExists", err)
	}

	if again, _ := os.ReadFile(path); !bytes.Equal(again, data) {
		t.Fatalf("existing file was changed")
	}
}

func TestZeppWorkoutFITUnknownSportIsGeneric(t *testing.T) {
	withZeppTestEnv(t)
	trackID := newWorkoutFITMock(t, 1, "0,95", http.StatusOK)

	out, _, err := runZeppWorkoutFIT(t, trackID, map[string]string{zeppFITFlag: filepath.Join(t.TempDir(), "run.fit")})
	if err != nil || !strings.Contains(out, `"sportName": "generic"`) || !strings.Contains(out, `"subSportName": "generic"`) {
		t.Fatalf("out %q err %v", out, err)
	}
}

func TestZeppWorkoutFITSportLookupFailureIsGenericWithNote(t *testing.T) {
	withZeppTestEnv(t)
	trackID := newWorkoutFITMock(t, 10, "0,95", http.StatusInternalServerError)

	out, stderr, err := runZeppWorkoutFIT(t, trackID, map[string]string{zeppFITFlag: filepath.Join(t.TempDir(), "x.fit"), "source": "synthetic.source"})
	if err != nil || !strings.Contains(out, `"sportName": "generic"`) || !strings.Contains(stderr, "sport type lookup failed") {
		t.Fatalf("out %q stderr %q err %v", out, stderr, err)
	}
}

func TestZeppWorkoutFITEmptySeriesWritesNothing(t *testing.T) {
	withZeppTestEnv(t)
	trackID := newWorkoutFITMock(t, 10, "", http.StatusOK)
	path := filepath.Join(t.TempDir(), "empty.fit")

	if _, _, err := runZeppWorkoutFIT(t, trackID, map[string]string{zeppFITFlag: path}); !errors.Is(err, icu.ErrZeppFITNoSamples) {
		t.Fatalf("err = %v, want ErrZeppFITNoSamples", err)
	}

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a file was written for an empty series: %v", err)
	}
}

func TestZeppWorkoutFITFlagValidation(t *testing.T) {
	withZeppTestEnv(t)

	if _, _, err := runZeppWorkoutFIT(t, "1", map[string]string{zeppFITFlag: " "}); !errors.Is(err, errMissingRequired) {
		t.Fatalf("blank --fit err = %v", err)
	}

	if _, _, err := runZeppWorkoutFIT(t, "1", map[string]string{zeppFITFlag: "a.fit", zeppHRSeriesFlag: "csv"}); !errors.Is(err, errInvalidValue) {
		t.Fatalf("--fit with --hr-series err = %v", err)
	}

	if !usageFlags(zeppWorkoutCommand().Usage)[zeppFITFlag] {
		t.Fatalf("usage does not document --fit")
	}
}

func TestZeppWorkoutFITCreateError(t *testing.T) {
	withZeppTestEnv(t)
	trackID := newWorkoutFITMock(t, 10, "0,95", http.StatusOK)

	missingDir := filepath.Join(t.TempDir(), "no-such-dir", "x.fit")
	if _, _, err := runZeppWorkoutFIT(t, trackID, map[string]string{zeppFITFlag: missingDir}); err == nil || errors.Is(err, errFITExists) ||
		!strings.Contains(err.Error(), "create fit file") || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want a wrapped create error", err)
	}
}
