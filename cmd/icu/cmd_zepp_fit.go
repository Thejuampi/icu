package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	icu "github.com/Thejuampi/icu"
)

const zeppFITFlag = "fit"

var errFITExists = errors.New("fit output file already exists")

// fitSportName and fitSubSportName name the FIT sport / sub_sport values
// the export writes.
func fitSportName(sport uint8) string {
	if sport == icu.FITSportCycling {
		return "cycling"
	}

	return "generic"
}

func fitSubSportName(subSport uint8) string {
	if subSport == icu.FITSubSportIndoorCycling {
		return "indoor_cycling"
	}

	return "generic"
}

type zeppFITOutput struct {
	Path      string `json:"path"`
	TrackID   string `json:"trackId"`
	SportType int    `json:"sportType"`
	SportName string `json:"sportName"`
	SubSport  string `json:"subSportName"`
	icu.FITSummary
}

// writeZeppWorkoutFIT writes the workout's HR samples as a FIT file. The
// real detail has no sport type, so it is read from the history; if that
// lookup fails the file is still written with sport generic and a note on
// stderr. An existing file is never overwritten. Nothing is uploaded.
func writeZeppWorkoutFIT(ctx context.Context, client *icu.ZeppClient, stdout, stderr io.Writer, path string, detail *icu.WorkoutDetail) error {
	if detail.SportType == 0 {
		sportType, err := client.WorkoutSportType(ctx, detail.TrackID)
		if err != nil {
			fmt.Fprintf(stderr, "Note: sport type lookup failed (%v); the FIT sport is generic.\n", err)
		}

		detail.SportType = sportType
	}

	data, summary, err := icu.EncodeZeppWorkoutFIT(detail)
	if err != nil {
		return fmt.Errorf("encode fit: %w", err)
	}

	noteDroppedHRSamples(stderr, summary.DroppedSamples)

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the user names the output path
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s", errFITExists, path)
	}

	if err != nil {
		return fmt.Errorf("create fit file: %w", err)
	}

	if _, err := file.Write(data); err != nil {
		_ = file.Close()

		return fmt.Errorf("write fit file: %w", err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("close fit file: %w", err)
	}

	return writeJSON(stdout, zeppFITOutput{
		Path: path, TrackID: detail.TrackID, SportType: detail.SportType,
		SportName: fitSportName(summary.Sport), SubSport: fitSubSportName(summary.SubSport), FITSummary: summary,
	})
}
