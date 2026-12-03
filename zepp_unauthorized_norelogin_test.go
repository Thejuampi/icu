package icu_test

import (
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Thejuampi/icu"
)

// TestZeppClientUnauthorizedDoesNotRelogin freezes the rule that a 401 from
// a Zepp data endpoint returns ErrZeppUnauthorized and does not hit the
// Android or web login paths (no silent re-login).
func TestZeppClientUnauthorizedDoesNotRelogin(t *testing.T) {
	t.Parallel()

	var authHits atomic.Int32
	srv := newZeppTestServer(func(record zeppRequestRecord) (int, string) {
		if isZeppAuthPath(record.Path) {
			authHits.Add(1)

			return http.StatusOK, `{}`
		}

		return http.StatusUnauthorized, `{}`
	})
	t.Cleanup(srv.Close)

	_, err := newTestZeppClient(srv).SportLoad(t.Context(), "2026-06-01", "2026-06-01")
	if !errors.Is(err, icu.ErrZeppUnauthorized) {
		t.Fatalf("err = %v, want ErrZeppUnauthorized", err)
	}
	if got := authHits.Load(); got != 0 {
		t.Fatalf("data 401 triggered %d login request(s); want no silent re-login", got)
	}
	if len(srv.records) == 0 {
		t.Fatal("expected a data request")
	}
	for _, record := range srv.records {
		if isZeppAuthPath(record.Path) {
			t.Fatalf("login path was requested: %s", record.Path)
		}
	}
}

func isZeppAuthPath(path string) bool {
	return strings.Contains(path, "/registrations/") ||
		strings.HasSuffix(path, "/client/login") ||
		strings.Contains(path, "/v2/client/login")
}
