package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Thejuampi/icu"
)

// newRedirectTestServer is the mock with redirect mode on: the sink is a
// second httptest listener, like the second port -redirect-sink opens.
func newRedirectTestServer(t *testing.T) (*httptest.Server, *httptest.Server) {
	t.Helper()

	dir := t.TempDir()
	writeFixture(t, dir, "api/v1/athlete/0.json", `{"id":"i0"}`)

	srv, err := newServer(dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	sink := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(sink.Close)

	srv.sink = newRedirectSink(sink.URL)
	sink.Config.Handler = srv.sink

	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	return ts, sink
}

func noFollowClient() *http.Client {
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// sent is the status and headers of one response (its body already closed).
type sent struct {
	StatusCode int
	Header     http.Header
}

func send(t *testing.T, client *http.Client, method, target, body string, header map[string]string) sent {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}

	if body != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	for name, value := range header {
		req.Header.Set(name, value)
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, resp.Body)

	return sent{StatusCode: resp.StatusCode, Header: resp.Header}
}

type leakReport struct {
	Count            int    `json:"count"`
	CodeReceived     bool   `json:"codeReceived"`
	APIKeyReceived   bool   `json:"apiKeyReceived"`
	AppTokenReceived bool   `json:"appTokenReceived"`
	Requests         []Leak `json:"requests"`
}

func leaks(t *testing.T, base string) leakReport {
	t.Helper()

	code, body := do(t, http.MethodGet, base+"/_mock/leaks", "")
	if code != http.StatusOK {
		t.Fatalf("leaks = %d %s", code, body)
	}

	var report leakReport
	if err := json.Unmarshal([]byte(body), &report); err != nil {
		t.Fatal(err)
	}

	return report
}

func TestRedirectModeOffKeepsNormalBehaviour(t *testing.T) {
	t.Parallel()

	ts := newTestServer(t)

	if code, _ := do(t, http.MethodGet, ts.URL+"/_mock/leaks", ""); code != http.StatusNotFound {
		t.Fatalf("leaks without redirect mode = %d, want 404", code)
	}

	if resp := send(t, noFollowClient(), http.MethodGet, ts.URL+"/_redirect/cross307/api/v1/athlete/0", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("redirect path without redirect mode = %d, want 404", resp.StatusCode)
	}
}

func TestRedirectModeLocations(t *testing.T) {
	t.Parallel()

	ts, sink := newRedirectTestServer(t)

	cases := []struct {
		path, location string
		status         int
	}{
		{"/_redirect/cross307/v2/client/login?x=1", sink.URL + "/v2/client/login?x=1", http.StatusTemporaryRedirect},
		{"/_redirect/cross308/api/v1/athlete/0", sink.URL + "/api/v1/athlete/0", http.StatusPermanentRedirect},
		{"/_redirect/same307/v2/client/login", "/v2/client/login", http.StatusTemporaryRedirect},
		{"/_redirect/same308/v1/data/band_data.json", "/v1/data/band_data.json", http.StatusPermanentRedirect},
		{"/_redirect/cross307-tokens/v2/registrations/tokens", sink.URL + "/v2/registrations/tokens", http.StatusTemporaryRedirect},
		{"/_redirect/cross307-tokens/registrations/fixture@example.invalid/tokens", sink.URL + "/registrations/fixture@example.invalid/tokens", http.StatusTemporaryRedirect},
	}

	for _, tc := range cases {
		resp := send(t, noFollowClient(), http.MethodPost, ts.URL+tc.path, "a=b", nil)
		if resp.StatusCode != tc.status || resp.Header.Get("Location") != tc.location {
			t.Errorf("%s = %d %q, want %d %q", tc.path, resp.StatusCode, resp.Header.Get("Location"), tc.status, tc.location)
		}
	}

	if resp := send(t, noFollowClient(), http.MethodGet, ts.URL+"/_redirect/sideways307/x", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown mode = %d, want 404", resp.StatusCode)
	}

	if resp := send(t, noFollowClient(), http.MethodGet, ts.URL+"/_redirect/cross301/x", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown status = %d, want 404", resp.StatusCode)
	}

	// The Android tokens and web registration endpoints under a plain mode
	// are served normally, so a login reaches the code-bearing call.
	resp := send(t, noFollowClient(), http.MethodPost, ts.URL+"/_redirect/cross307/v2/registrations/tokens", "", nil)
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(resp.Header.Get("Location"), "access="+mockZeppAccessCode) {
		t.Fatalf("tokens under cross307 = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	webForm := url.Values{"password": {"synthetic"}, "client_id": {"HuaMi"}, "app_name": {mockWebZeppAppName}, "json_response": {"true"}}.Encode()
	webHeaders := map[string]string{"App_name": mockWebZeppAppName, "Content-Type": "application/x-www-form-urlencoded"}
	resp = send(t, noFollowClient(), http.MethodPost, ts.URL+"/_redirect/same307/registrations/fixture@example.invalid/tokens", webForm, webHeaders)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("web registration under same307 = %d", resp.StatusCode)
	}

	if got := leaks(t, ts.URL); got.Count != 0 {
		t.Fatalf("nothing followed, sink count = %d", got.Count)
	}
}

func TestRedirectModeSyntheticZeppLogin(t *testing.T) {
	t.Parallel()

	ts, _ := newRedirectTestServer(t)

	form := url.Values{"code": {mockZeppAccessCode}}.Encode()
	if resp := send(t, noFollowClient(), http.MethodPost, ts.URL+mockZeppLoginPath, form, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("login with code = %d", resp.StatusCode)
	}

	if resp := send(t, noFollowClient(), http.MethodPost, ts.URL+mockZeppLoginPath, "code=wrong", nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("login with wrong code = %d", resp.StatusCode)
	}

	// Same-origin redirect completes: a following client ends on the login.
	follow := &http.Client{}
	if resp := send(t, follow, http.MethodPost, ts.URL+"/_redirect/same307"+mockZeppLoginPath, form, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin login = %d", resp.StatusCode)
	}

	if got := leaks(t, ts.URL); got.Count != 0 {
		t.Fatalf("same-origin redirect reached the sink: %+v", got)
	}
}

func TestRedirectModeSyntheticZeppWebLogin(t *testing.T) {
	t.Parallel()

	ts, sink := newRedirectTestServer(t)
	auth, err := icu.ZeppWebLogin("fixture@example.invalid", "synthetic-password", ts.URL)
	if err != nil || auth == nil || auth.AppToken != "mock-web-app-token" || auth.CountryCode != "US" {
		t.Fatalf("web login did not receive the mock web session, err=%v", err)
	}

	mobileForm := url.Values{"code": {mockZeppWebCode}, "app_name": {"com.huami.midong"}}.Encode()
	if resp := send(t, noFollowClient(), http.MethodPost, ts.URL+mockZeppLoginPath, mobileForm, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("web access code with Android app name: HTTP %d, want 401", resp.StatusCode)
	}

	registrationPath := "/registrations/fixture@example.invalid/tokens"
	if resp := send(t, noFollowClient(), http.MethodPost, ts.URL+registrationPath, "a=b", nil); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("incomplete web registration: HTTP %d, want 400", resp.StatusCode)
	}

	auth, err = icu.ZeppWebLogin("fixture@example.invalid", "synthetic-password", ts.URL+"/_redirect/same307")
	if err != nil || auth == nil || auth.AppToken != "mock-web-app-token" {
		t.Fatalf("web login under same307 should follow the login redirect, err=%v", err)
	}

	if _, err := icu.ZeppWebLogin("fixture@example.invalid", "synthetic-password", ts.URL+"/_redirect/cross307"); err == nil {
		t.Fatal("web login followed a cross-host login redirect")
	}
	if got := leaks(t, ts.URL); got.Count != 0 {
		t.Fatalf("unexpected request to the redirect sink %s", sink.URL)
	}
}

func TestRedirectSinkRecordsAndRedacts(t *testing.T) {
	t.Parallel()

	ts, _ := newRedirectTestServer(t)

	// A client that follows cross-host redirects (what the fix prevents)
	// leaks everything into the sink: the report must say so without echoing
	// the secret values.
	follow := &http.Client{}
	send(t, follow, http.MethodPost, ts.URL+"/_redirect/cross307"+mockZeppLoginPath+"?code=q-secret", "code=body-secret",
		map[string]string{"Apptoken": "token-secret", "Authorization": "Basic key-secret"})

	report := leaks(t, ts.URL)
	if report.Count != 1 || !report.CodeReceived || !report.AppTokenReceived {
		t.Fatalf("report = %+v", report)
	}

	got := report.Requests[0]
	if got.Method != http.MethodPost || got.Path != mockZeppLoginPath || got.Headers["Apptoken"] != redactedValue ||
		len(got.FormKeys) != 1 || got.FormKeys[0] != "code" || got.QueryKeys[0] != "code" {
		t.Fatalf("leak = %+v", got)
	}

	_, raw := do(t, http.MethodGet, ts.URL+"/_mock/leaks", "")
	for _, secret := range []string{"q-secret", "body-secret", "token-secret", "key-secret"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("leak report echoes %q: %s", secret, raw)
		}
	}

	if code, _ := do(t, http.MethodPost, ts.URL+"/_mock/reset", ""); code != http.StatusOK {
		t.Fatalf("reset = %d", code)
	}

	if got := leaks(t, ts.URL); got.Count != 0 || got.CodeReceived {
		t.Fatalf("after reset = %+v", got)
	}
}

func TestRedirectSinkReportsAPIKey(t *testing.T) {
	t.Parallel()

	ts, sink := newRedirectTestServer(t)

	send(t, noFollowClient(), http.MethodGet, sink.URL+"/api/v1/athlete/0", "", map[string]string{"Authorization": "Basic key-secret"})

	report := leaks(t, ts.URL)
	if !report.APIKeyReceived || report.Requests[0].Headers["Authorization"] != redactedValue || report.Requests[0].FormKeys != nil {
		t.Fatalf("report = %+v", report)
	}
}

func TestRunRedirectSink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFixture(t, dir, "api/v1/athlete/0.json", `{"id":"i0"}`)

	ctx, cancel := context.WithCancel(context.Background())
	out := &syncBuffer{}
	done := make(chan int, 1)

	go func() { done <- run(ctx, []string{"-fixtures", dir, "-redirect-sink"}, out, io.Discard) }()

	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(out.String(), "listening on") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	var mainURL, sinkURL string

	for line := range strings.SplitSeq(out.String(), "\n") {
		if after, ok := strings.CutPrefix(line, "icu-mock listening on "); ok {
			mainURL = after
		}

		if after, ok := strings.CutPrefix(line, "icu-mock redirect sink on "); ok {
			sinkURL = after
		}
	}

	if mainURL == "" || sinkURL == "" || mainURL == sinkURL {
		t.Fatalf("output = %q", out.String())
	}

	resp := send(t, noFollowClient(), http.MethodPost, mainURL+"/_redirect/cross308"+mockZeppLoginPath, "code=x", nil)
	if resp.StatusCode != http.StatusPermanentRedirect || resp.Header.Get("Location") != sinkURL+mockZeppLoginPath {
		t.Fatalf("redirect = %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}

	cancel()

	if code := <-done; code != 0 {
		t.Fatalf("run = %d", code)
	}

	if code := run(context.Background(), []string{"-fixtures", dir, "-redirect-sink", "-host", "256.0.0.1", "-allow-non-loopback"}, io.Discard, io.Discard); code != 2 {
		t.Fatalf("bad host with sink = %d", code)
	}
}

// TestZeppAuthHitsCountsAndroidAndWeb freezes GET /_mock/zepp-auth-hits:
// a web login must not increment Android counters, and an Android login
// must not increment the web counters.
func TestZeppAuthHitsCountsAndroidAndWeb(t *testing.T) {
	t.Parallel()

	ts, _ := newRedirectTestServer(t)
	if got := zeppAuthHitsOf(t, ts.URL); got != (zeppAuthHits{}) {
		t.Fatalf("hits before login = %+v, want zero", got)
	}

	if _, err := icu.ZeppWebLogin("fixture@example.invalid", "synthetic-password", ts.URL); err != nil {
		t.Fatalf("web login: %v", err)
	}
	if got := zeppAuthHitsOf(t, ts.URL); got.AndroidTokens != 0 || got.AndroidLogins != 0 ||
		got.WebRegistrations != 1 || got.WebLogins != 1 {
		t.Fatalf("after web login = %+v, want 0 android and 1 web registration+login", got)
	}

	if _, err := icu.ZeppLoginWithURLs(ts.URL+mockZeppTokensPath, ts.URL+mockZeppLoginPath, "u@example.invalid", "synthetic"); err != nil {
		t.Fatalf("android login: %v", err)
	}
	if got := zeppAuthHitsOf(t, ts.URL); got.AndroidTokens != 1 || got.AndroidLogins != 1 ||
		got.WebRegistrations != 1 || got.WebLogins != 1 {
		t.Fatalf("after android login = %+v, want 1 android token+login and preserved web counts", got)
	}

	if code, _ := do(t, http.MethodPost, ts.URL+"/_mock/reset", ""); code != http.StatusOK {
		t.Fatalf("reset = %d", code)
	}
	if got := zeppAuthHitsOf(t, ts.URL); got != (zeppAuthHits{}) {
		t.Fatalf("hits after reset = %+v, want zero", got)
	}
}

func zeppAuthHitsOf(t *testing.T, base string) zeppAuthHits {
	t.Helper()

	code, body := do(t, http.MethodGet, base+"/_mock/zepp-auth-hits", "")
	if code != http.StatusOK {
		t.Fatalf("zepp-auth-hits = %d %s", code, body)
	}

	var hits zeppAuthHits
	if err := json.Unmarshal([]byte(body), &hits); err != nil {
		t.Fatal(err)
	}

	return hits
}
