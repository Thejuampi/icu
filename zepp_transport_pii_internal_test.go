package icu

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestWrapZeppTransportErrorOmitsSentinelPII(t *testing.T) {
	t.Parallel()

	userID := "sentinel-user-7f3a"
	deviceID := "sentinel-device-aa-bb-cc-dd-ee-ff"
	token := "sentinel-token-9c2e4b"
	rawURL := "https://api.example.invalid/users/" + userID + "/events?userId=" + userID +
		"&device_id=" + deviceID + "&token=" + token + "&app_token=" + token + "&login_token=" + token
	// Same sentinels, keys in a different order and in uppercase, so
	// redaction cannot depend on a fixed query layout or original case.
	upperURL := "https://api.example.invalid/users/" + userID + "/events?TOKEN=" + token +
		"&DEVICE_ID=" + deviceID + "&USERID=" + userID + "&APP_TOKEN=" + token + "&LOGIN_TOKEN=" + token

	sentinels := []string{
		userID,
		deviceID,
		token,
		"userId=" + userID,
		"USERID=" + userID,
		"device_id=" + deviceID,
		"DEVICE_ID=" + deviceID,
		"token=" + token,
		"TOKEN=" + token,
		"app_token=" + token,
		"APP_TOKEN=" + token,
		"login_token=" + token,
		"LOGIN_TOKEN=" + token,
	}

	cases := []struct {
		name     string
		endpoint string
		userID   string
		inner    error
	}{
		{
			name:     "url.Error peels the raw URL",
			endpoint: rawURL,
			userID:   userID,
			inner:    &url.Error{Op: "Get", URL: rawURL, Err: errors.New("connection refused")},
		},
		{
			name:     "cause text contains the raw URL",
			endpoint: rawURL,
			userID:   userID,
			inner:    fmt.Errorf("Get %s: i/o timeout", rawURL),
		},
		{
			name:     "cause text with uppercase query keys in another order",
			endpoint: upperURL,
			userID:   userID,
			inner:    fmt.Errorf("Get %s: i/o timeout", upperURL),
		},
		{
			name:     "userinfo token in the URL",
			endpoint: "https://fixture-user:" + token + "@api.example.invalid/users/" + userID + "/events",
			userID:   userID,
			inner:    &url.Error{Op: "Get", URL: "https://fixture-user:" + token + "@api.example.invalid/users/" + userID + "/events", Err: errors.New("connection refused")},
		},
		{
			// Same signature as the Android login in zepp_auth.go (email is
			// passed as the userID argument).
			name:     "Android login-style cause with token query",
			endpoint: "https://api-user-us2.example.invalid/v2/registrations/tokens",
			userID:   "fixture@example.invalid",
			inner:    fmt.Errorf("Get %s: i/o timeout", "https://api-user-us2.example.invalid/v2/registrations/tokens?EMAIL=fixture@example.invalid&LOGIN_TOKEN="+token),
		},
		{
			// No :// and no userID in the cause: redaction must still
			// trigger on sensitive query keys alone.
			name:     "query-only cause without a URL",
			endpoint: "https://api.example.invalid/users/me/events",
			userID:   "",
			inner:    fmt.Errorf("upstream failed: token=%s&device_id=%s", token, deviceID),
		},
		{
			name:     "query-only cause with uppercase keys",
			endpoint: "https://api.example.invalid/users/me/events",
			userID:   "",
			inner:    fmt.Errorf("upstream failed: TOKEN=%s&DEVICE_ID=%s&LOGIN_TOKEN=%s&APP_TOKEN=%s", token, deviceID, token, token),
		},
		{
			name:     "JSON quoted login_token field",
			endpoint: "https://api.example.invalid/users/me/events",
			userID:   "",
			inner:    fmt.Errorf(`upstream failed: {"login_token":"%s"}`, token),
		},
		{
			name:     "JSON-ish login_token colon value",
			endpoint: "https://api.example.invalid/users/me/events",
			userID:   "",
			inner:    fmt.Errorf("upstream failed: login_token: %s", token),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := wrapZeppTransport("do request", tc.endpoint, tc.userID, tc.inner)
			if err == nil {
				t.Fatal("expected an error")
			}
			msg := err.Error()
			blocked := append([]string{}, sentinels...)
			blocked = append(blocked, rawURL, upperURL, tc.userID, token)
			var uerr *url.Error
			if errors.As(tc.inner, &uerr) {
				blocked = append(blocked, uerr.URL)
			}
			for _, sentinel := range blocked {
				if sentinel != "" && strings.Contains(msg, sentinel) {
					t.Errorf("Error() leaked %q: %q", sentinel, msg)
				}
			}
		})
	}
}

func TestZeppWebLoginTransportErrorIsGeneric(t *testing.T) {
	// Web login does not call wrapZeppTransport; it must still not leak
	// the endpoint or the email. Listen but never Accept.
	ln, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	old := zeppAuthTimeout
	zeppAuthTimeout = 80 * time.Millisecond
	t.Cleanup(func() { zeppAuthTimeout = old })

	email := "fixture@example.invalid"
	base := "http://" + ln.Addr().String()
	_, err = ZeppWebLogin(email, "synthetic-only", base)
	if err == nil {
		t.Fatal("expected a timeout")
	}
	msg := err.Error()
	for _, sentinel := range []string{email, ln.Addr().String(), base, "token="} {
		if strings.Contains(msg, sentinel) {
			t.Fatalf("web login Error() leaked %q: %q", sentinel, msg)
		}
	}
}
