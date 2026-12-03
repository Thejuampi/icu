package icu

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
)

// FIT export of a Zepp workout's per-second heart rate.
//
// The file is the minimal FIT activity: file_id (type activity), a timer
// start event, one record per HR sample (timestamp, heart_rate), a timer
// stop event, one lap, one session and one activity message. Little-endian,
// FIT protocol 1.0 header (14 bytes) with header CRC and a file CRC.
// Timestamps are FIT epoch seconds (UTC, since 1989-12-31T00:00:00Z).

var (
	// ErrZeppFITNoSamples reports a workout without HR samples: no FIT is
	// written for it.
	ErrZeppFITNoSamples = errors.New("zepp fit: the workout has no heart_rate samples")
	// ErrZeppFITTime reports a sample time FIT cannot hold.
	ErrZeppFITTime = errors.New("zepp fit: sample time is outside the FIT timestamp range")
	// ErrZeppFITOrder reports samples that go back in time.
	ErrZeppFITOrder = errors.New("zepp fit: samples are not in time order")
	// ErrZeppFITBPM reports a sample outside the valid HR range.
	ErrZeppFITBPM = errors.New("zepp fit: sample heart rate is out of range")
)

const (
	// FITEpochUnix is 1989-12-31T00:00:00Z in UNIX seconds.
	FITEpochUnix = int64(631065600)
	// fitMinAbsoluteTime is the smallest absolute FIT date_time
	// (0x10000000); lower values are relative times.
	fitMinAbsoluteTime = int64(0x10000000)
	fitMaxTime         = int64(0xFFFFFFFE)

	fitCRCMask         = 0x0FFF
	fitHeaderSize      = 14
	fitProtocolVersion = 0x10 // 1.0
	fitProfileVersion  = 2132 // 21.32

	fitDefinitionHeader = 0x40

	fitBaseEnum   = 0x00
	fitBaseUint8  = 0x02
	fitBaseUint16 = 0x84
	fitBaseUint32 = 0x86

	fitMsgFileID   = 0
	fitMsgSession  = 18
	fitMsgLap      = 19
	fitMsgRecord   = 20
	fitMsgEvent    = 21
	fitMsgActivity = 34

	fitFieldTimestamp = 253

	fitFileActivity        = 4
	fitManufacturerDevelop = 255
	fitEventTimer          = 0
	fitEventLap            = 9
	fitEventActivity       = 26
	fitEventTypeStart      = 0
	fitEventTypeStop       = 1
	fitEventTypeStopAll    = 4
	fitActivityManual      = 0
	fitMillis              = 1000

	// FITSportGeneric / FITSportCycling and the sub sports used here.
	FITSportGeneric           = 0
	FITSportCycling           = 2
	FITSubSportGeneric        = 0
	FITSubSportIndoorCycling  = 6
	zeppSportTypeStationaryBk = 10
)

// ZeppFITSport maps a Zepp sportType to FIT sport and sub_sport. Only
// 10 (stationary bike, confirmed against real pairs) is mapped, to
// cycling / indoor_cycling; every other value is generic / generic.
//
//nolint:gocritic // (sport, subSport) reads clearly as a pair
func ZeppFITSport(sportType int) (uint8, uint8) {
	if sportType == zeppSportTypeStationaryBk {
		return FITSportCycling, FITSubSportIndoorCycling
	}

	return FITSportGeneric, FITSubSportGeneric
}

// FITSummary describes an encoded FIT file.
type FITSummary struct {
	Records        int   `json:"records"`
	Sport          uint8 `json:"sport"`
	SubSport       uint8 `json:"subSport"`
	StartEpochSec  int64 `json:"startEpochSec"`
	ElapsedSec     int64 `json:"elapsedSec"`
	AvgHR          int   `json:"avgHr"`
	MaxHR          int   `json:"maxHr"`
	Bytes          int   `json:"bytes"`
	DroppedSamples int   `json:"droppedSamples"`
}

type fitField struct {
	num, size, base uint8
}

type fitWriter struct {
	data bytes.Buffer
}

func (w *fitWriter) define(local uint8, global uint16, fields []fitField) {
	w.data.WriteByte(fitDefinitionHeader | local)
	w.data.WriteByte(0) // reserved
	w.data.WriteByte(0) // little endian
	_ = binary.Write(&w.data, binary.LittleEndian, global)
	w.data.WriteByte(uint8(len(fields))) //nolint:gosec // at most a dozen fields

	for _, f := range fields {
		w.data.Write([]byte{f.num, f.size, f.base})
	}
}

// write emits one data message; values follow the definition's field order
// and are truncated to each field's size.
func (w *fitWriter) write(local uint8, fields []fitField, values ...uint32) {
	w.data.WriteByte(local)

	for i, f := range fields {
		v := values[i]

		switch f.size {
		case 1:
			w.data.WriteByte(uint8(v)) //nolint:gosec // field is 1 byte
		case 2:
			_ = binary.Write(&w.data, binary.LittleEndian, uint16(v)) //nolint:gosec // field is 2 bytes
		default:
			_ = binary.Write(&w.data, binary.LittleEndian, v)
		}
	}
}

// fitCRC is the FIT CRC-16 (CRC-16/ARC, nibble table from the FIT
// protocol) of data.
func fitCRC(data []byte) uint16 {
	var crc uint16

	table := [16]uint16{
		0x0000, 0xCC01, 0xD801, 0x1400, 0xF001, 0x3C00, 0x2800, 0xE401,
		0xA001, 0x6C00, 0x7800, 0xB401, 0x5000, 0x9C01, 0x8801, 0x4400,
	}

	for _, b := range data {
		tmp := table[crc&0xF]
		crc = (crc >> 4) & fitCRCMask
		crc = crc ^ tmp ^ table[b&0xF]
		tmp = table[crc&0xF]
		crc = (crc >> 4) & fitCRCMask
		crc = crc ^ tmp ^ table[(b>>4)&0xF]
	}

	return crc
}

// fitTime converts UNIX seconds to a FIT date_time.
func fitTime(unix int64) (uint32, error) {
	t := unix - FITEpochUnix
	if t < fitMinAbsoluteTime || t > fitMaxTime {
		return 0, ErrZeppFITTime
	}

	return uint32(t), nil //nolint:gosec // range checked above
}

//nolint:gochecknoglobals // fixed FIT message layouts
var (
	fitFileIDFields = []fitField{
		{0, 1, fitBaseEnum}, {1, 2, fitBaseUint16}, {2, 2, fitBaseUint16}, {4, 4, fitBaseUint32},
	}
	fitEventFields = []fitField{
		{fitFieldTimestamp, 4, fitBaseUint32}, {0, 1, fitBaseEnum}, {1, 1, fitBaseEnum},
	}
	fitRecordFields = []fitField{
		{fitFieldTimestamp, 4, fitBaseUint32}, {3, 1, fitBaseUint8},
	}
	fitLapFields = []fitField{
		{fitFieldTimestamp, 4, fitBaseUint32},
		{2, 4, fitBaseUint32},
		{7, 4, fitBaseUint32},
		{8, 4, fitBaseUint32},
		{0, 1, fitBaseEnum},
		{1, 1, fitBaseEnum},
		{15, 1, fitBaseUint8},
		{16, 1, fitBaseUint8},
		{25, 1, fitBaseEnum},
	}
	fitSessionFields = []fitField{
		{fitFieldTimestamp, 4, fitBaseUint32},
		{2, 4, fitBaseUint32},
		{7, 4, fitBaseUint32},
		{8, 4, fitBaseUint32},
		{0, 1, fitBaseEnum},
		{1, 1, fitBaseEnum},
		{5, 1, fitBaseEnum},
		{6, 1, fitBaseEnum},
		{16, 1, fitBaseUint8},
		{17, 1, fitBaseUint8},
		{25, 2, fitBaseUint16},
		{26, 2, fitBaseUint16},
	}
	fitActivityFields = []fitField{
		{fitFieldTimestamp, 4, fitBaseUint32},
		{0, 4, fitBaseUint32},
		{1, 2, fitBaseUint16},
		{2, 1, fitBaseEnum},
		{3, 1, fitBaseEnum},
		{4, 1, fitBaseEnum},
	}
)

const (
	fitLocalFileID uint8 = iota
	fitLocalEvent
	fitLocalRecord
	fitLocalLap
	fitLocalSession
	fitLocalActivity
)

// EncodeZeppWorkoutFIT encodes the workout's HR samples as a FIT activity.
// The start time is the series base (first sample epoch minus its offset),
// the end time the last sample. Samples must be in time order and inside
// [ZeppMinValidBPM, ZeppMaxValidBPM]; an empty series is ErrZeppFITNoSamples.
func EncodeZeppWorkoutFIT(detail *WorkoutDetail) ([]byte, FITSummary, error) {
	samples := detail.HRSamples
	if len(samples) == 0 {
		return nil, FITSummary{}, ErrZeppFITNoSamples
	}

	startUnix := samples[0].EpochSec - int64(samples[0].OffsetSec)

	start, err := fitTime(startUnix)
	if err != nil {
		return nil, FITSummary{}, err
	}

	times := make([]uint32, len(samples))
	sum, maxHR := 0, 0

	for i, sample := range samples {
		t, err := fitTime(sample.EpochSec)
		if err != nil {
			return nil, FITSummary{}, err
		}

		if t < start || (i > 0 && t < times[i-1]) {
			return nil, FITSummary{}, ErrZeppFITOrder
		}

		if sample.BPM < ZeppMinValidBPM || sample.BPM > ZeppMaxValidBPM {
			return nil, FITSummary{}, ErrZeppFITBPM
		}

		times[i] = t
		sum += sample.BPM
		maxHR = max(maxHR, sample.BPM)
	}

	end := times[len(times)-1]
	elapsedMS := (end - start) * fitMillis
	avgHR := (sum + len(samples)/2) / len(samples)
	sport, subSport := ZeppFITSport(detail.SportType)

	var w fitWriter

	w.define(fitLocalFileID, fitMsgFileID, fitFileIDFields)
	w.write(fitLocalFileID, fitFileIDFields, fitFileActivity, fitManufacturerDevelop, 0, start)

	w.define(fitLocalEvent, fitMsgEvent, fitEventFields)
	w.write(fitLocalEvent, fitEventFields, start, fitEventTimer, fitEventTypeStart)

	w.define(fitLocalRecord, fitMsgRecord, fitRecordFields)

	for i, s := range samples {
		w.write(fitLocalRecord, fitRecordFields, times[i], uint32(s.BPM)) //nolint:gosec // bpm range checked
	}

	w.write(fitLocalEvent, fitEventFields, end, fitEventTimer, fitEventTypeStopAll)

	w.define(fitLocalLap, fitMsgLap, fitLapFields)
	w.write(fitLocalLap, fitLapFields, end, start, elapsedMS, elapsedMS,
		fitEventLap, fitEventTypeStop, uint32(avgHR), uint32(maxHR), uint32(sport)) //nolint:gosec // bpm range checked

	w.define(fitLocalSession, fitMsgSession, fitSessionFields)
	w.write(fitLocalSession, fitSessionFields, end, start, elapsedMS, elapsedMS,
		fitEventLap, fitEventTypeStop, uint32(sport), uint32(subSport), uint32(avgHR), uint32(maxHR), 0, 1) //nolint:gosec // bpm range checked

	w.define(fitLocalActivity, fitMsgActivity, fitActivityFields)
	w.write(fitLocalActivity, fitActivityFields, end, elapsedMS, 1, fitActivityManual, fitEventActivity, fitEventTypeStop)

	body := w.data.Bytes()

	header := make([]byte, fitHeaderSize)
	header[0] = fitHeaderSize
	header[1] = fitProtocolVersion
	binary.LittleEndian.PutUint16(header[2:4], fitProfileVersion)
	binary.LittleEndian.PutUint32(header[4:8], uint32(len(body))) //nolint:gosec // bounded by the sample cap
	copy(header[8:12], ".FIT")
	binary.LittleEndian.PutUint16(header[12:14], fitCRC(header[:12]))

	out := make([]byte, 0, len(header)+len(body)+2)
	out = append(out, header...)
	out = append(out, body...)
	out = binary.LittleEndian.AppendUint16(out, fitCRC(out))

	return out, FITSummary{
		Records: len(samples), Sport: sport, SubSport: subSport,
		StartEpochSec: startUnix, ElapsedSec: int64(end - start),
		AvgHR: avgHR, MaxHR: maxHR, Bytes: len(out),
		DroppedSamples: detail.DroppedHRSamples,
	}, nil
}

// WorkoutSportType returns the history `type` (sportType) of a workout,
// paging /v1/sport/run/history.json like WorkoutSource. The real detail
// carries no type, so the FIT export reads it from the history.
func (c *ZeppClient) WorkoutSportType(ctx context.Context, trackID string) (int, error) {
	if err := c.ensureAuthenticated(); err != nil {
		return 0, err
	}

	want, err := strconv.ParseInt(trackID, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse trackid: %w", err)
	}

	cursor := int64(0)

	for range zeppWorkoutHistoryPages {
		page, next, err := c.workoutsPage(ctx, ZeppWorkoutDetailSegment, cursor)
		if err != nil {
			return 0, err
		}

		for i := range page {
			if page[i].TrackID == trackID {
				return page[i].SportType, nil
			}
		}

		if next <= 0 || len(page) == 0 {
			break
		}

		if last, err := strconv.ParseInt(page[len(page)-1].TrackID, 10, 64); err == nil && last < want {
			break
		}

		cursor = next
	}

	return 0, fmt.Errorf("%w: trackid %s", ErrZeppWorkoutNotFound, trackID)
}
