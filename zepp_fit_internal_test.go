package icu

import (
	"encoding/binary"
	"errors"
	"strings"
	"testing"
	"time"
)

// fitMessage is one decoded FIT data message: global number and field
// values by field number.
type fitMessage struct {
	global uint16
	fields map[uint8]uint32
}

// decodeFITForTest is an in-house FIT reader used only to round-trip the
// encoder: it checks the header, both CRCs and decodes normal-header
// definition and data messages.
func decodeFITForTest(t *testing.T, data []byte) []fitMessage {
	t.Helper()

	if len(data) < fitHeaderSize+2 || data[0] != fitHeaderSize || string(data[8:12]) != ".FIT" {
		t.Fatalf("bad FIT header")
	}

	if got, want := binary.LittleEndian.Uint16(data[12:14]), fitCRC(data[:12]); got != want {
		t.Fatalf("header CRC = %#x, want %#x", got, want)
	}

	size := int(binary.LittleEndian.Uint32(data[4:8]))
	if len(data) != fitHeaderSize+size+2 {
		t.Fatalf("data size %d does not match file length %d", size, len(data))
	}

	if fitCRC(data) != 0 {
		t.Fatalf("file CRC does not check")
	}

	type def struct {
		global uint16
		fields []fitField
	}

	defs := map[uint8]def{}
	body := data[fitHeaderSize : fitHeaderSize+size]

	var out []fitMessage

	for i := 0; i < len(body); {
		header := body[i]
		local := header & 0x0F
		i++

		if header&fitDefinitionHeader != 0 {
			global := binary.LittleEndian.Uint16(body[i+2 : i+4])
			n := int(body[i+4])
			i += 5

			fields := make([]fitField, n)
			for k := range n {
				fields[k] = fitField{body[i], body[i+1], body[i+2]}
				i += 3
			}

			defs[local] = def{global, fields}

			continue
		}

		d, ok := defs[local]
		if !ok {
			t.Fatalf("data message for undefined local type %d", local)
		}

		msg := fitMessage{global: d.global, fields: map[uint8]uint32{}}

		for _, f := range d.fields {
			switch f.size {
			case 1:
				msg.fields[f.num] = uint32(body[i])
			case 2:
				msg.fields[f.num] = uint32(binary.LittleEndian.Uint16(body[i : i+2]))
			default:
				msg.fields[f.num] = binary.LittleEndian.Uint32(body[i : i+4])
			}

			i += int(f.size)
		}

		out = append(out, msg)
	}

	return out
}

func fitMessages(msgs []fitMessage, global uint16) []fitMessage {
	var out []fitMessage

	for _, m := range msgs {
		if m.global == global {
			out = append(out, m)
		}
	}

	return out
}

// syntheticSamples builds n samples, one per second, from start.
func syntheticSamples(start int64, n int) []ZeppHRSample {
	out := make([]ZeppHRSample, n)
	for i := range out {
		out[i] = ZeppHRSample{OffsetSec: i, EpochSec: start + int64(i), BPM: 100 + i%50}
	}

	return out
}

func TestFITCRCMatchesCRC16ARCVector(t *testing.T) {
	t.Parallel()

	if got := fitCRC([]byte("123456789")); got != 0xBB3D {
		t.Fatalf("crc = %#x, want 0xbb3d", got)
	}
}

func TestEncodeZeppWorkoutFITRoundTrip(t *testing.T) {
	t.Parallel()

	start := time.Date(2030, 3, 4, 7, 0, 0, 0, time.UTC).Unix()
	samples := []ZeppHRSample{
		{OffsetSec: 0, EpochSec: start, BPM: 95},
		{OffsetSec: 1, EpochSec: start + 1, BPM: 97},
		{OffsetSec: 3, EpochSec: start + 3, BPM: 120},
		{OffsetSec: 4, EpochSec: start + 4, BPM: 150},
	}

	data, summary, err := EncodeZeppWorkoutFIT(&WorkoutDetail{SportType: 10, HRSamples: samples})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	want := FITSummary{
		Records: 4, Sport: FITSportCycling, SubSport: FITSubSportIndoorCycling,
		StartEpochSec: start, ElapsedSec: 4, AvgHR: 116, MaxHR: 150, Bytes: len(data),
	}
	if summary != want {
		t.Fatalf("summary = %+v, want %+v", summary, want)
	}

	msgs := decodeFITForTest(t, data)
	fitStart := uint32(start - FITEpochUnix) //nolint:gosec // test value in range

	if fid := fitMessages(msgs, fitMsgFileID); len(fid) != 1 || fid[0].fields[0] != fitFileActivity || fid[0].fields[4] != fitStart {
		t.Fatalf("file_id = %+v", fid)
	}

	records := fitMessages(msgs, fitMsgRecord)
	if len(records) != len(samples) {
		t.Fatalf("records = %d, want %d", len(records), len(samples))
	}

	for i, r := range records {
		if r.fields[fitFieldTimestamp] != fitStart+uint32(samples[i].OffsetSec) || r.fields[3] != uint32(samples[i].BPM) { //nolint:gosec // small test values
			t.Fatalf("record %d = %+v, want %+v", i, r.fields, samples[i])
		}
	}

	events := fitMessages(msgs, fitMsgEvent)
	if len(events) != 2 || events[0].fields[1] != fitEventTypeStart || events[1].fields[1] != fitEventTypeStopAll ||
		events[0].fields[fitFieldTimestamp] != fitStart || events[1].fields[fitFieldTimestamp] != fitStart+4 {
		t.Fatalf("events = %+v", events)
	}

	lap := fitMessages(msgs, fitMsgLap)
	if len(lap) != 1 || lap[0].fields[2] != fitStart || lap[0].fields[7] != 4000 || lap[0].fields[15] != 116 || lap[0].fields[16] != 150 || lap[0].fields[25] != FITSportCycling {
		t.Fatalf("lap = %+v", lap)
	}

	session := fitMessages(msgs, fitMsgSession)
	if len(session) != 1 || session[0].fields[5] != FITSportCycling || session[0].fields[6] != FITSubSportIndoorCycling ||
		session[0].fields[7] != 4000 || session[0].fields[8] != 4000 || session[0].fields[26] != 1 || session[0].fields[fitFieldTimestamp] != fitStart+4 {
		t.Fatalf("session = %+v", session)
	}

	activity := fitMessages(msgs, fitMsgActivity)
	if len(activity) != 1 || activity[0].fields[1] != 1 || activity[0].fields[0] != 4000 || activity[0].fields[3] != fitEventActivity {
		t.Fatalf("activity = %+v", activity)
	}

	// Any flipped byte breaks the file CRC.
	broken := append([]byte(nil), data...)
	broken[fitHeaderSize+3] ^= 0xFF

	if fitCRC(broken) == 0 {
		t.Fatalf("corrupted file still passes the CRC")
	}
}

func TestEncodeZeppWorkoutFITStartsAtSeriesBase(t *testing.T) {
	t.Parallel()

	start := time.Date(2030, 3, 4, 7, 0, 0, 0, time.UTC).Unix()

	// The first sample is 5 s in: the activity starts at the series base.
	_, summary, err := EncodeZeppWorkoutFIT(&WorkoutDetail{HRSamples: []ZeppHRSample{{OffsetSec: 5, EpochSec: start + 5, BPM: 90}}})
	if err != nil || summary.StartEpochSec != start || summary.ElapsedSec != 5 {
		t.Fatalf("summary = %+v err %v", summary, err)
	}
}

func TestEncodeZeppWorkoutFITEmptySeries(t *testing.T) {
	t.Parallel()

	data, _, err := EncodeZeppWorkoutFIT(&WorkoutDetail{SportType: 10})
	if !errors.Is(err, ErrZeppFITNoSamples) || data != nil {
		t.Fatalf("err = %v, data %d bytes; want ErrZeppFITNoSamples and no data", err, len(data))
	}
}

func TestEncodeZeppWorkoutFITLongSession(t *testing.T) {
	t.Parallel()

	start := time.Date(2030, 6, 1, 0, 0, 0, 0, time.UTC).Unix()

	data, summary, err := EncodeZeppWorkoutFIT(&WorkoutDetail{SportType: 10, HRSamples: syntheticSamples(start, zeppMaxHRSamples)})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	if summary.Records != zeppMaxHRSamples || summary.ElapsedSec != zeppMaxHRSamples-1 {
		t.Fatalf("summary = %+v", summary)
	}

	if got := len(fitMessages(decodeFITForTest(t, data), fitMsgRecord)); got != zeppMaxHRSamples {
		t.Fatalf("records = %d", got)
	}
}

// Timestamps are UTC epoch seconds: a session across the US DST change
// (2030-11-03 06:00 UTC) stays one sample per second with no gap or repeat.
func TestEncodeZeppWorkoutFITAcrossDSTIsUTC(t *testing.T) {
	t.Parallel()

	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("tzdata: %v", err)
	}

	start := time.Date(2030, 11, 3, 1, 30, 0, 0, ny).Unix() // EDT, before the fall-back
	const n = 2 * 3600

	data, _, err := EncodeZeppWorkoutFIT(&WorkoutDetail{HRSamples: syntheticSamples(start, n)})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	records := fitMessages(decodeFITForTest(t, data), fitMsgRecord)
	for i, r := range records {
		if want := uint32(start + int64(i) - FITEpochUnix); r.fields[fitFieldTimestamp] != want { //nolint:gosec // test value in range
			t.Fatalf("record %d timestamp %d, want %d", i, r.fields[fitFieldTimestamp], want)
		}
	}

	if len(records) != n {
		t.Fatalf("records = %d, want %d", len(records), n)
	}
}

func TestZeppFITSportUnknownIsGeneric(t *testing.T) {
	t.Parallel()

	for _, sportType := range []int{0, 1, 3, 9, 11, 14, 18, 999, -1} {
		if sport, sub := ZeppFITSport(sportType); sport != FITSportGeneric || sub != FITSubSportGeneric {
			t.Fatalf("sportType %d = %d/%d, want generic", sportType, sport, sub)
		}
	}

	if sport, sub := ZeppFITSport(10); sport != FITSportCycling || sub != FITSubSportIndoorCycling {
		t.Fatalf("sportType 10 = %d/%d", sport, sub)
	}
}

func TestEncodeZeppWorkoutFITRejectsBadSamples(t *testing.T) {
	t.Parallel()

	start := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Unix()

	for name, tc := range map[string]struct {
		samples []ZeppHRSample
		want    error
	}{
		"out of order":   {[]ZeppHRSample{{0, start, 90}, {2, start + 2, 90}, {1, start + 1, 90}}, ErrZeppFITOrder},
		"before start":   {[]ZeppHRSample{{1, start + 1, 90}, {0, start - 5, 90}}, ErrZeppFITOrder},
		"bpm low":        {[]ZeppHRSample{{0, start, ZeppMinValidBPM - 1}}, ErrZeppFITBPM},
		"bpm high":       {[]ZeppHRSample{{0, start, ZeppMaxValidBPM + 1}}, ErrZeppFITBPM},
		"pre-1998 start": {[]ZeppHRSample{{0, FITEpochUnix + 10, 90}}, ErrZeppFITTime},
		"past uint32":    {[]ZeppHRSample{{0, start, 90}, {1, FITEpochUnix + fitMaxTime + 1, 90}}, ErrZeppFITTime},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if _, _, err := EncodeZeppWorkoutFIT(&WorkoutDetail{HRSamples: tc.samples}); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestParseZeppHeartRateRejectsOverflowAndRange(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		series string
		start  int64
		want   string
	}{
		"dt past 48 h":   {"0,95;172801,0", 0, "pair 2 time delta runs past 172800 s"},
		"cumulative dt":  {"0,95;100000,0;72801,0", 0, "pair 3 time delta runs past"},
		"huge dt":        {"0,95;99999999999999999999,0", 0, "pair 2 has a bad time delta"},
		"negative start": {"0,95", -1, "workout start is out of range"},
		"start too big":  {"0,95", zeppMaxStartSec + 1, "workout start is out of range"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, dropped, err := parseZeppHeartRate(tc.series, tc.start)
			if !errors.Is(err, ErrZeppWorkoutHeartRate) || !strings.Contains(err.Error(), tc.want) || dropped != 0 {
				t.Fatalf("err = %v dropped %d, want %q", err, dropped, tc.want)
			}
		})
	}

	// Exactly 48 h and the documented bounds are accepted.
	got, dropped, err := parseZeppHeartRate("0,20;172800,230", zeppMaxStartSec)
	if err != nil || dropped != 0 || len(got) != 2 || got[1].OffsetSec != zeppMaxWorkoutOffsetSec || got[1].BPM != ZeppMaxValidBPM {
		t.Fatalf("bounds: %+v dropped %d err %v", got, dropped, err)
	}
}

func TestParseZeppHeartRateDropsOutOfRangeBPMKeepingOffsets(t *testing.T) {
	t.Parallel()

	// 0 at the start, 0 then 251 then 19 in the middle, 0 at the end.
	// Offsets of kept samples stay on the original timeline (the series does not shift).
	got, dropped, err := parseZeppHeartRate("0,0;,95;,-95;,96;2,155;,-232;,101;,-120", 1000)
	want := []ZeppHRSample{
		{OffsetSec: 1, EpochSec: 1001, BPM: 95},
		{OffsetSec: 3, EpochSec: 1003, BPM: 96},
		{OffsetSec: 7, EpochSec: 1007, BPM: 120},
	}
	if err != nil || dropped != 5 || len(got) != len(want) {
		t.Fatalf("got %+v dropped %d err %v, want 3 samples dropped 5", got, dropped, err)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sample %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestParseZeppHeartRateAllInvalidIsError(t *testing.T) {
	t.Parallel()

	for name, series := range map[string]string{
		"all zeros":    "0,0;,0;,0",
		"low mid high": "0,0;,19;,232",
		"single zero":  "0,0",
		"single high":  "0,251",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, dropped, err := parseZeppHeartRate(series, 1000)
			if !errors.Is(err, ErrZeppWorkoutNoValidHR) || got != nil || dropped == 0 {
				t.Fatalf("got %+v dropped %d err %v, want ErrZeppWorkoutNoValidHR", got, dropped, err)
			}
		})
	}
}

func TestParseZeppHeartRateEmptySeriesIsNotAnError(t *testing.T) {
	t.Parallel()

	got, dropped, err := parseZeppHeartRate("", 1000)
	if err != nil || dropped != 0 || got != nil {
		t.Fatalf("got %+v dropped %d err %v", got, dropped, err)
	}
}

func TestZeppDistanceRejectsNegative(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{`-1`, `"-5"`, `"-0.6"`} {
		var d zeppDistance
		if err := d.UnmarshalJSON([]byte(raw)); !errors.Is(err, ErrZeppWorkoutDistance) || !strings.Contains(err.Error(), "negative") {
			t.Fatalf("%s: err = %v, want negative distance error", raw, err)
		}
	}

	var d zeppDistance
	if err := d.UnmarshalJSON([]byte(`"-0"`)); err != nil || d != 0 {
		t.Fatalf("-0: d=%d err %v", d, err)
	}
}
