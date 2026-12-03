package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestZeppMockBikeWorkoutRealShape(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	code, body := zeppGet(t, srv.URL+"/v1/sport/run/history.json", "tok")
	data, _ := body["data"].(map[string]any)
	summary, _ := data["summary"].([]any)
	found := false
	for _, raw := range summary {
		item, _ := raw.(map[string]any)
		if item["trackid"] == mockBikeTrackID() {
			found = item["type"] == float64(mockBikeSportType) && item["source"] == mockWorkoutSource
		}
	}
	if code != http.StatusOK || !found {
		t.Fatalf("history code=%d has no type-10 bike item", code)
	}

	code, body = zeppGet(t, srv.URL+"/v1/sport/run/detail.json?trackid="+mockBikeTrackID()+"&source="+mockWorkoutSource+"&userid=u1", "tok")
	detail, _ := body["data"].(map[string]any)
	dist, isString := detail["distance"].(string)
	hr, _ := detail["heart_rate"].(string)
	if code != http.StatusOK || !isString || dist != mockBikeDistanceKm || !strings.HasPrefix(hr, "0,95;") {
		t.Fatalf("detail code=%d distance=%v heart_rate prefix=%.10q", code, detail["distance"], hr)
	}
}

func TestZeppMockBikeHeartRateSeries(t *testing.T) {
	t.Parallel()

	pairs := strings.Split(mockBikeHeartRate(), ";")
	offset, bpm, skips := 0, 0, 0
	for i, pair := range pairs {
		dt, dhr, _ := strings.Cut(pair, ",")
		step := 1
		switch {
		case i == 0:
			step = 0
		case dt == "2":
			step = 2
			skips++
		case dt != "":
			t.Fatalf("pair %d dt=%q", i, dt)
		}
		offset += step
		n := 0
		for _, c := range strings.TrimPrefix(dhr, "-") {
			n = n*10 + int(c-'0')
		}
		if strings.HasPrefix(dhr, "-") {
			n = -n
		}
		bpm += n
		if bpm != mockBikeHR(offset) {
			t.Fatalf("pair %d: bpm %d, want %d at %d s", i, bpm, mockBikeHR(offset), offset)
		}
	}
	if skips == 0 || offset < mockBikeDurationS-1 {
		t.Fatalf("offset %d skips %d", offset, skips)
	}
}

func TestZeppMockBikeGapWorkoutRealShape(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	code, body := zeppGet(t, srv.URL+"/v1/sport/run/history.json", "tok")
	data, _ := body["data"].(map[string]any)
	summary, _ := data["summary"].([]any)
	found := false
	for _, raw := range summary {
		item, _ := raw.(map[string]any)
		if item["trackid"] == mockBikeGapTrackID() {
			found = item["type"] == float64(mockBikeSportType)
		}
	}
	if code != http.StatusOK || !found {
		t.Fatalf("history code=%d has no gap-bike item", code)
	}

	code, body = zeppGet(t, srv.URL+"/v1/sport/run/detail.json?trackid="+mockBikeGapTrackID()+"&source="+mockWorkoutSource+"&userid=u1", "tok")
	detail, _ := body["data"].(map[string]any)
	if code != http.StatusOK || detail["heart_rate"] != mockBikeGapHeartRate() {
		t.Fatalf("detail code=%d heart_rate=%v", code, detail["heart_rate"])
	}
}
