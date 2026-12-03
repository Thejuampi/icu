package icu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Request forms for the series that the real backend rejected with the
// earlier forms. Sources for each form are cited at the call sites.
const (
	zeppWatchStatisticsLimit = "900"
	zeppBloodPressureSources = "com.huami.midong.associated,com.huami.midong"
	zeppLegacyEventsPageSize = 200
	zeppLegacyEventsMaxPages = 100
	zeppWorkoutHistoryPages  = 50
	zeppParamUserIDLower     = "userid"
	// zeppDayMillis is one day in milliseconds.
	zeppDayMillis = int64(24 * time.Hour / time.Millisecond)

	// ZeppManualDataDefaultType is the manualData record type used when the
	// caller does not pick one (zepp-health-cli default).
	ZeppManualDataDefaultType = "sleep"
	// ZeppWorkoutDetailSegment is the sport segment that serves the detail
	// of every sport; other segments 404 on the real backend.
	ZeppWorkoutDetailSegment = "run"
	// ZeppWorkoutDefaultSource is the detail `source` used when the history
	// summary carries none (amazfit-mcp fallback).
	ZeppWorkoutDefaultSource = "run.mi.com"
)

var (
	// ErrZeppDateRange reports an inverted date range.
	ErrZeppDateRange = errors.New("invalid zepp date range")
	// ErrZeppSeriesRejected reports that the backend rejected a series
	// request (4xx/5xx other than 401/403). The message names the series,
	// the endpoint and the likely cause.
	ErrZeppSeriesRejected = errors.New("zepp rejected the series request")
	// ErrZeppWorkoutEmpty reports a workout detail without data.
	ErrZeppWorkoutEmpty = errors.New("zepp workout detail is empty")
	// ErrZeppWorkoutNotFound reports a trackid missing from the history.
	ErrZeppWorkoutNotFound = errors.New("zepp workout not found in history")
	// ErrZeppTooManyPages reports that a paged series reached the
	// zeppLegacyEventsMaxPages cap with more items still advertised.
	ErrZeppTooManyPages = errors.New("zepp events exceeded the page limit")
)

// zeppSeriesStatusError turns a non-200 status into an error that names the
// series, the endpoint and the likely cause. 401/403 keep ErrZeppUnauthorized.
func zeppSeriesStatusError(series, endpoint string, status int, cause string) error {
	base := zeppStatusError(status)
	if errors.Is(base, ErrZeppUnauthorized) {
		return fmt.Errorf("zepp %s: %w", series, base)
	}

	return fmt.Errorf("%w: zepp %s: %s returned HTTP %d; likely cause: %s (%w)",
		ErrZeppSeriesRejected, series, endpoint, status, cause, base)
}

// getWithAppHeaders sends a GET with the app headers the working V2 events
// calls use and returns the status and the body.
func (c *ZeppClient) getWithAppHeaders(ctx context.Context, endpoint string) (int, []byte, error) {
	if err := c.ensureAuthenticated(); err != nil {
		return 0, nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return 0, nil, wrapZeppTransport("create request", endpoint, c.userID, err)
	}

	req.Header.Set("Apptoken", c.appToken)
	req.Header.Set("Appname", "com.xiaomi.hm.health")
	req.Header.Set("Appplatform", "web")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, wrapZeppTransport("do request", endpoint, c.userID, err)
	}
	defer resp.Body.Close()

	body, err := readZeppBody(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("read response: %w", err)
	}

	return resp.StatusCode, body, nil
}

// fetchSeries GETs a series endpoint and maps a non-200 status to a
// series error.
func (c *ZeppClient) fetchSeries(ctx context.Context, series, label, cause, endpoint string) ([]byte, error) {
	status, body, err := c.getWithAppHeaders(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	if status != http.StatusOK {
		return nil, zeppSeriesStatusError(series, label, status, cause)
	}

	return body, nil
}

// legacyEvents reads /users/{id}/events for one eventType between two
// epoch-millisecond bounds and returns `{"items":[...]}` with every page.
//
// Request form (ha-zepp async_fetch_user_events, zepp-health-cli events_user,
// amazfit-mcp events): `eventType`, `from`/`to` in ms, `limit`, `userId`,
// with the app headers; pages follow the response's `next.timestamp`.
// The earlier form sent no app headers, no `userId` and `limit=1000`, and
// got HTTP 500 from the real backend.
func (c *ZeppClient) legacyEvents(ctx context.Context, series, eventType string, from, to int64) ([]byte, error) {
	label := "/users/{id}/events?eventType=" + eventType
	cause := "the legacy events request form (app headers, userId, limit, from/to in ms) " +
		"is not confirmed for web-login tokens"

	items := []json.RawMessage{}
	seen := map[string]bool{}
	cursor := from
	more := true

	for range zeppLegacyEventsMaxPages {
		query := url.Values{
			zeppParamEventType: {eventType},
			"from":             {strconv.FormatInt(cursor, 10)},
			"to":               {strconv.FormatInt(to, 10)},
			zeppParamLimit:     {strconv.Itoa(zeppLegacyEventsPageSize)},
			"userId":           {c.userID},
		}

		endpoint := c.eventsBase + "/users/" + url.PathEscape(c.userID) + "/events?" + query.Encode()

		body, err := c.fetchSeries(ctx, series, label, cause, endpoint)
		if err != nil {
			return nil, err
		}

		var page struct {
			Items []json.RawMessage `json:"items"`
			Next  *struct {
				Timestamp int64 `json:"timestamp"`
			} `json:"next"`
		}

		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("decode response: %w", err)
		}

		added := 0

		for _, item := range page.Items {
			key := string(bytes.TrimSpace(item))
			if seen[key] {
				continue
			}

			seen[key] = true
			items = append(items, item)
			added++
		}

		if page.Next == nil || page.Next.Timestamp <= cursor || added == 0 {
			more = false

			break
		}

		cursor = page.Next.Timestamp
	}

	if more {
		return nil, fmt.Errorf("%w: zepp %s: stopped after %d pages of up to %d items at %s",
			ErrZeppTooManyPages, series, zeppLegacyEventsMaxPages, zeppLegacyEventsPageSize, label)
	}

	out, err := json.Marshal(map[string][]json.RawMessage{"items": items})
	if err != nil {
		return nil, fmt.Errorf("encode events: %w", err)
	}

	return out, nil
}

// filterManualDataByDate keeps the entries whose timestamp falls in the
// inclusive UTC date range.
func filterManualDataByDate(entries []ZeppManualDataEntry, oldest, newest string) ([]ZeppManualDataEntry, error) {
	from, err := parseDateToMillis(oldest)
	if err != nil {
		return nil, fmt.Errorf("parse oldest date: %w", err)
	}

	to, err := parseDateEndOfDayMillis(newest)
	if err != nil {
		return nil, fmt.Errorf("parse newest date: %w", err)
	}

	out := make([]ZeppManualDataEntry, 0, len(entries))

	for _, entry := range entries {
		if entry.Timestamp >= from && entry.Timestamp <= to {
			out = append(out, entry)
		}
	}

	return out, nil
}

// WorkoutSource returns the history `source` of a workout, paging back
// through /v1/sport/run/history.json (which lists every sport) until the
// trackid is found or the history is older than it (amazfit-mcp
// workout_summary).
func (c *ZeppClient) WorkoutSource(ctx context.Context, trackID string) (string, error) {
	if err := c.ensureAuthenticated(); err != nil {
		return "", err
	}

	want, err := strconv.ParseInt(trackID, 10, 64)
	if err != nil {
		return "", fmt.Errorf("parse trackid %q: %w", trackID, err)
	}

	cursor := int64(0)

	for range zeppWorkoutHistoryPages {
		page, next, err := c.workoutsPage(ctx, ZeppWorkoutDetailSegment, cursor)
		if err != nil {
			return "", err
		}

		for i := range page {
			if page[i].TrackID != trackID {
				continue
			}

			if page[i].Source == "" {
				return ZeppWorkoutDefaultSource, nil
			}

			return page[i].Source, nil
		}

		if next <= 0 || len(page) == 0 {
			break
		}

		if last, err := strconv.ParseInt(page[len(page)-1].TrackID, 10, 64); err == nil && last < want {
			break
		}

		cursor = next
	}

	return "", fmt.Errorf("%w: trackid %s", ErrZeppWorkoutNotFound, trackID)
}

// zeppTrackIDString accepts a trackid encoded as a JSON string or number.
type zeppTrackIDString string

func (t *zeppTrackIDString) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*t = ""

		return nil
	}

	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return fmt.Errorf("decode trackid: %w", err)
		}

		*t = zeppTrackIDString(s)

		return nil
	}

	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return fmt.Errorf("decode trackid: %w", err)
	}

	*t = zeppTrackIDString(n.String())

	return nil
}

// zeppRedactedError is a transport error whose Error() text is sanitized
// (no raw URL, query or user id) but which Unwraps to the inner cause so
// errors.Is/As still see context.Canceled, DeadlineExceeded and net.Error.
type zeppRedactedError struct {
	msg   string
	cause error
}

func (e *zeppRedactedError) Error() string { return e.msg }
func (e *zeppRedactedError) Unwrap() error { return e.cause }

func (e *zeppRedactedError) Timeout() bool {
	var netErr net.Error

	return errors.As(e.cause, &netErr) && netErr.Timeout()
}

func (e *zeppRedactedError) Temporary() bool {
	var netErr net.Error

	return errors.As(e.cause, &netErr) && netErr.Temporary() //nolint:staticcheck // Temporary is deprecated but still used by some callers
}

// wrapZeppTransport peels *url.Error values so the raw URL never appears,
// then wraps the inner cause. When the cause's own text is already clean
// it uses %w; otherwise a zeppRedactedError keeps a sanitized Error() and
// still Unwraps to the cause.
func wrapZeppTransport(op, endpoint, userID string, err error) error {
	shape := redactZeppEndpoint(endpoint)
	cause := err
	verb := "request"

	for {
		var urlErr *url.Error
		if !errors.As(cause, &urlErr) || urlErr.Err == nil {
			break
		}

		if urlErr.Op != "" {
			verb = urlErr.Op
		}

		cause = urlErr.Err
	}

	if cause == nil {
		cause = errors.New("request failed")
	}

	if transportMessageNeedsRedaction(cause.Error(), userID, endpoint) {
		return &zeppRedactedError{
			msg:   fmt.Sprintf("%s: %s %s: %s", op, verb, shape, redactTransportMessage(cause.Error(), userID, endpoint)),
			cause: cause,
		}
	}

	return fmt.Errorf("%s: %s %s: %w", op, verb, shape, cause)
}

func transportMessageNeedsRedaction(msg, userID, endpoint string) bool {
	if userID != "" && strings.Contains(msg, userID) {
		return true
	}
	if messageHasSensitiveURL(msg) {
		return true
	}
	// Query-only or JSON-ish fields (token=, "login_token":"...", login_token: ...)
	// must be redacted even when the cause has no URL and no userID.
	if redactSensitiveQueryParams(msg) != msg {
		return true
	}

	if endpoint == "" {
		return false
	}

	if strings.Contains(msg, endpoint) {
		return true
	}

	u, err := url.Parse(endpoint)
	if err != nil || u.RawQuery == "" {
		return false
	}

	return strings.Contains(msg, strings.TrimSuffix(endpoint, "?"+u.RawQuery))
}

func redactTransportMessage(msg, userID, endpoint string) string {
	// Redact every URL in the text first so query-string removal does not
	// depend on replacing userID or matching the exact endpoint string.
	msg = redactURLsInText(msg)
	if endpoint != "" {
		shape := redactZeppEndpoint(endpoint)
		if shape != "{redacted}" {
			msg = strings.ReplaceAll(msg, endpoint, shape)
			if u, err := url.Parse(endpoint); err == nil && u.RawQuery != "" {
				msg = strings.ReplaceAll(msg, strings.TrimSuffix(endpoint, "?"+u.RawQuery), shape)
			}
		}
	}
	msg = redactSensitiveQueryParams(msg)

	return redactUserID(msg, userID)
}

// redactZeppEndpoint keeps the scheme, host and path shape of a Zepp URL,
// replaces a user id or registration identity in the path with `{id}`, and
// drops userinfo, query and fragment. The path is built by hand so `{id}`
// is not percent-encoded.
func redactZeppEndpoint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Path == "" && u.Host == "") {
		return "{redacted}"
	}

	parts := strings.Split(u.Path, "/")
	for i := 1; i < len(parts); i++ {
		switch parts[i-1] {
		case "users":
			if parts[i] != "" && parts[i] != "me" {
				parts[i] = "{id}"
			}
		case "registrations":
			if parts[i] != "" && parts[i] != "tokens" {
				parts[i] = "{id}"
			}
		}
	}

	var b strings.Builder
	if u.Scheme != "" {
		b.WriteString(u.Scheme)
		b.WriteString("://")
	}

	b.WriteString(u.Host)
	b.WriteString(strings.Join(parts, "/"))

	return b.String()
}

func redactUserID(msg, userID string) string {
	if userID == "" || !strings.Contains(msg, userID) {
		return msg
	}

	return strings.ReplaceAll(msg, userID, "{id}")
}

func messageHasSensitiveURL(msg string) bool {
	for _, raw := range urlsInText(msg) {
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if u.RawQuery != "" || u.User != nil || u.Fragment != "" {
			return true
		}
	}

	return false
}

// redactURLsInText replaces every URL in msg with redactZeppEndpoint, which
// keeps the scheme, host and path shape and drops userinfo, query and fragment.
func redactURLsInText(msg string) string {
	var b strings.Builder
	i := 0
	for {
		start, end, ok := nextURL(msg, i)
		if !ok {
			b.WriteString(msg[i:])

			return b.String()
		}
		b.WriteString(msg[i:start])
		b.WriteString(redactZeppEndpoint(msg[start:end]))
		i = end
	}
}

func urlsInText(msg string) []string {
	var out []string
	i := 0
	for {
		start, end, ok := nextURL(msg, i)
		if !ok {
			return out
		}
		out = append(out, msg[start:end])
		i = end
	}
}

func nextURL(msg string, from int) (int, int, bool) {
	idx := strings.Index(msg[from:], "://")
	if idx < 0 {
		return 0, 0, false
	}
	colon := from + idx
	schemeStart := colon
	for schemeStart > from && isURLSchemeByte(msg[schemeStart-1]) {
		schemeStart--
	}
	if schemeStart == colon || !isLetterByte(msg[schemeStart]) {
		return nextURL(msg, colon+3)
	}
	end := colon + 3
	for end < len(msg) && !isURLStopByte(msg[end]) {
		end++
	}
	trimmed := trimURLPunct(msg[schemeStart:end])

	return schemeStart, schemeStart + len(trimmed), true
}

func isURLSchemeByte(c byte) bool {
	return isLetterByte(c) || (c >= '0' && c <= '9') || c == '+' || c == '.' || c == '-'
}

func isLetterByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isURLStopByte(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '<', '>', '"', '\'':
		return true
	default:
		return false
	}
}

func trimURLPunct(raw string) string {
	for raw != "" {
		c := raw[len(raw)-1]
		switch c {
		case '.', ',', ';', ')', ']', '}', '"', '\'', ':':
			raw = raw[:len(raw)-1]
		default:
			return raw
		}
	}

	return raw
}

// redactSensitiveQueryParams replaces values of userId, device_id and any
// key containing "token" (case-insensitive), including query-string
// assignments (token=) and JSON-ish fields ("login_token":"value" or
// login_token: value), so leftovers still get stripped if a URL was not
// recognized as one.
func redactSensitiveQueryParams(msg string) string {
	var b strings.Builder
	i := 0
	for i < len(msg) {
		sep := nextFieldSep(msg, i)
		if sep < 0 {
			b.WriteString(msg[i:])

			return b.String()
		}
		if msg[sep] == ':' && sep+2 < len(msg) && msg[sep+1] == '/' && msg[sep+2] == '/' {
			b.WriteString(msg[i : sep+3])
			i = sep + 3

			continue
		}
		key := fieldKey(msg, sep)
		if key != "" && isSensitiveQueryKey(key) {
			valStart := sep + 1
			if msg[sep] == ':' {
				for valStart < len(msg) && isFieldSpace(msg[valStart]) {
					valStart++
				}
			}
			b.WriteString(msg[i:valStart])
			quoted := valStart < len(msg) && msg[valStart] == '"'
			if quoted {
				b.WriteString(`"{redacted}"`)
			} else {
				b.WriteString("{redacted}")
			}
			i = fieldValueEnd(msg, valStart, msg[sep])

			continue
		}
		b.WriteString(msg[i : sep+1])
		i = sep + 1
	}

	return b.String()
}

func nextFieldSep(msg string, from int) int {
	eq := strings.IndexByte(msg[from:], '=')
	colon := strings.IndexByte(msg[from:], ':')
	switch {
	case eq < 0 && colon < 0:
		return -1
	case eq < 0:
		return from + colon
	case colon < 0:
		return from + eq
	case eq < colon:
		return from + eq
	default:
		return from + colon
	}
}

func fieldKey(msg string, sep int) string {
	end := sep
	if end > 0 && (msg[end-1] == '"' || msg[end-1] == '\'') {
		end--
	}
	start := end
	for start > 0 && isFieldKeyByte(msg[start-1]) {
		start--
	}

	return strings.Trim(msg[start:end], `"'`)
}

func isFieldKeyByte(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
}

func isFieldSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func fieldValueEnd(msg string, from int, sep byte) int {
	if from < len(msg) && msg[from] == '"' {
		end := from + 1
		for end < len(msg) {
			if msg[end] == '\\' && end+1 < len(msg) {
				end += 2

				continue
			}
			if msg[end] == '"' {
				return end + 1
			}
			end++
		}

		return end
	}
	if sep == '=' {
		return queryValueEnd(msg, from)
	}
	end := from
	for end < len(msg) {
		switch msg[end] {
		case ',', '}', '&', ' ', '\t', '\n', '\r':
			return end
		}
		end++
	}

	return end
}

func queryValueEnd(msg string, from int) int {
	e := from
	for e < len(msg) {
		c := msg[e]
		switch c {
		case '&', ' ', '\t', '\n', '\r', '#', '?':
			return e
		}
		e++
	}

	return e
}

func isSensitiveQueryKey(key string) bool {
	k := strings.ToLower(key)
	switch k {
	case "userid", "user_id", "user-id", "deviceid", "device_id", "device-id":
		return true
	default:
		return strings.Contains(k, "token")
	}
}
