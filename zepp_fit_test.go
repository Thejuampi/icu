package icu_test

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/Thejuampi/icu"
)

// Two synthetic history pages (small trackids): page 1 newer, page 2 older.
func sportTypeHistoryServer(t *testing.T) *icu.ZeppClient {
	t.Helper()

	srv := newZeppTestServer(func(record zeppRequestRecord) (int, string) {
		if record.Path != "/v1/sport/run/history.json" {
			return http.StatusNotFound, err404
		}

		q, _ := url.ParseQuery(record.Query)
		if q.Get("trackid") == "" {
			return http.StatusOK, `{"code":1,"data":{"next":300,"summary":[{"trackid":"500","type":10},{"trackid":"400","type":1}]}}`
		}

		return http.StatusOK, `{"code":1,"data":{"next":-1,"summary":[{"trackid":"300","type":11},{"trackid":"200","type":10}]}}`
	})
	t.Cleanup(srv.Close)

	return newTestZeppClient(srv)
}

func TestZeppWorkoutSportTypePagesHistory(t *testing.T) {
	t.Parallel()

	client := sportTypeHistoryServer(t)

	for trackID, want := range map[string]int{"500": 10, "400": 1, "300": 11, "200": 10} {
		got, err := client.WorkoutSportType(t.Context(), trackID)
		if err != nil || got != want {
			t.Fatalf("trackid %s: type %d err %v, want %d", trackID, got, err, want)
		}
	}
}

func TestZeppWorkoutSportTypeNotFoundAndBadID(t *testing.T) {
	t.Parallel()

	client := sportTypeHistoryServer(t)

	// 450 is newer than page 1's last item and missing: stops after page 1.
	for _, id := range []string{"450", "100"} {
		if _, err := client.WorkoutSportType(t.Context(), id); !errors.Is(err, icu.ErrZeppWorkoutNotFound) {
			t.Fatalf("%s: err = %v, want ErrZeppWorkoutNotFound", id, err)
		}
	}

	var numErr *strconv.NumError
	if _, err := client.WorkoutSportType(t.Context(), "abc"); !errors.As(err, &numErr) {
		t.Fatalf("err = %v, want a wrapped *strconv.NumError", err)
	}
}

func TestZeppWorkoutSportTypeServerErrorAndAuth(t *testing.T) {
	t.Parallel()

	srv := newZeppTestServer(func(zeppRequestRecord) (int, string) {
		return http.StatusInternalServerError, `{}`
	})
	t.Cleanup(srv.Close)

	if _, err := newTestZeppClient(srv).WorkoutSportType(t.Context(), "5"); !errors.Is(err, icu.ErrZeppServer) {
		t.Fatalf("err = %v, want ErrZeppServer", err)
	}

	unauth := icu.NewZeppClientFromAuth(&icu.ZeppAuthResult{})
	if _, err := unauth.WorkoutSportType(t.Context(), "5"); !errors.Is(err, icu.ErrZeppNotAuthenticated) {
		t.Fatalf("err = %v, want ErrZeppNotAuthenticated", err)
	}
}
