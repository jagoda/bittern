package apply

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// The generated Frigate config and its live destination. The renderer owns the
// source path; apply owns the destination in the fixed target map.
const (
	frigateConfigSource      = "frigate/config.yml"
	frigateConfigDestination = "var/lib/bittern/frigate/config.yml"
)

// FrigateRecordView is the record block a running engine reports from
// GET /api/config. A nil field means the engine answered without that value,
// which is a mismatch rather than a zero. The three fields are the ones the
// product renderer sets from storage.recording.retention_days and the record
// policy in defaults/frigate.yaml.
type FrigateRecordView struct {
	Enabled        *bool    `json:"enabled,omitempty"`
	ContinuousDays *float64 `json:"continuous_days,omitempty"`
	MotionDays     *float64 `json:"motion_days,omitempty"`
}

// Matches reports whether the running engine reports every field with the
// expected value.
func (v FrigateRecordView) Matches(expect FrigateRecord) bool {
	return len(v.Mismatches(expect)) == 0
}

// Mismatches names every field that differs, with the live value and the value
// the generated configuration expects. The wording is owner-facing: it is the
// text that reaches the operation record and the result page.
func (v FrigateRecordView) Mismatches(expect FrigateRecord) []string {
	var mismatches []string
	if v.Enabled == nil {
		mismatches = append(mismatches, missingField("record.enabled", formatBool(expect.Enabled)))
	} else if *v.Enabled != expect.Enabled {
		mismatches = append(mismatches, mismatchedField("record.enabled", formatBool(*v.Enabled), formatBool(expect.Enabled)))
	}
	if v.ContinuousDays == nil {
		mismatches = append(mismatches, missingField("record.continuous.days", formatDays(expect.ContinuousDays)))
	} else if *v.ContinuousDays != expect.ContinuousDays {
		mismatches = append(mismatches, mismatchedField("record.continuous.days", formatDays(*v.ContinuousDays), formatDays(expect.ContinuousDays)))
	}
	if v.MotionDays == nil {
		mismatches = append(mismatches, missingField("record.motion.days", formatDays(expect.MotionDays)))
	} else if *v.MotionDays != expect.MotionDays {
		mismatches = append(mismatches, mismatchedField("record.motion.days", formatDays(*v.MotionDays), formatDays(expect.MotionDays)))
	}
	return mismatches
}

func mismatchedField(field, live, expected string) string {
	return fmt.Sprintf("%s: the running Frigate reports %s, the generated configuration expects %s", field, live, expected)
}

func missingField(field, expected string) string {
	return fmt.Sprintf("%s: the running Frigate reports no value, the generated configuration expects %s", field, expected)
}

func formatBool(value bool) string {
	return strconv.FormatBool(value)
}

// formatDays keeps retention values readable. Frigate declares days as a
// float, while the renderer writes whole days, so 14.0 must read as "14".
func formatDays(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// frigateRecordMismatchReason turns the field list into the failure reason the
// health gate records. It names the repair, not only the difference, because
// the operation result is what the owner and support see.
func frigateRecordMismatchReason(mismatches []string) string {
	return "the running Frigate record block does not match the generated configuration: " +
		strings.Join(mismatches, "; ") +
		". The container did not load the generated config.yml; rerun the apply and, if it repeats, check \"docker inspect frigate\" for the /config/config.yml mount."
}

// frigateRecordFromConfig extracts the record block the renderer wrote. The
// renderer always emits all three values, so a missing value is a renderer bug
// or a hand-edited generation and the apply refuses before any live change.
func frigateRecordFromConfig(data []byte) (FrigateRecord, error) {
	var document struct {
		Record *struct {
			Enabled    *bool `yaml:"enabled"`
			Continuous *struct {
				Days *float64 `yaml:"days"`
			} `yaml:"continuous"`
			Motion *struct {
				Days *float64 `yaml:"days"`
			} `yaml:"motion"`
		} `yaml:"record"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		return FrigateRecord{}, fmt.Errorf("apply: parse the generated Frigate config: %w", err)
	}
	record := document.Record
	if record == nil || record.Enabled == nil ||
		record.Continuous == nil || record.Continuous.Days == nil ||
		record.Motion == nil || record.Motion.Days == nil {
		return FrigateRecord{}, fmt.Errorf("apply: the generated Frigate config has no complete record block (record.enabled, record.continuous.days, record.motion.days)")
	}
	return FrigateRecord{
		Enabled:        *record.Enabled,
		ContinuousDays: *record.Continuous.Days,
		MotionDays:     *record.Motion.Days,
	}, nil
}

// frigateRecordExpectation parses the record block from the generated Frigate
// config. A transaction without a Frigate config has no expectation to verify.
func frigateRecordExpectation(targets []Target, files map[string][]byte) (*FrigateRecord, error) {
	for _, target := range targets {
		if target.Destination != frigateConfigDestination {
			continue
		}
		data, ok := files[target.Source]
		if !ok {
			return nil, fmt.Errorf("apply: target %s has no generated data", target.Source)
		}
		record, err := frigateRecordFromConfig(data)
		if err != nil {
			return nil, err
		}
		return &record, nil
	}
	return nil, nil
}

// frigateRecordFromGeneration reads the same expectation back from a
// generation on disk. The rollback uses it to verify the engine after it
// restores the previous files. A generation that cannot supply a complete
// record block degrades to the liveness check rather than failing the rollback
// before it restores anything.
func frigateRecordFromGeneration(root string, generation int, manifest *Manifest) *FrigateRecord {
	for _, record := range manifest.Files {
		if record.Destination != frigateConfigDestination {
			continue
		}
		data, err := readGenerationFile(root, generation, record.Source)
		if err != nil {
			return nil
		}
		parsed, err := frigateRecordFromConfig(data)
		if err != nil {
			return nil
		}
		return &parsed
	}
	return nil
}

// liveFileDrift compares every generated file with the live file before the
// plan is written. Apply owns the live files, so a missing or different file
// is drift even when the generation manifest still records the desired hash.
// Rewriting it and restarting its unit is the repair; a truly converged
// appliance still writes nothing.
func liveFileDrift(options Options, records []FileRecord) (map[string]bool, error) {
	reader, ok := options.System.(LiveFileReader)
	if !ok {
		return nil, nil
	}
	drifted := make(map[string]bool)
	for _, record := range records {
		path, err := livePath(options.LiveRoot, record.Destination)
		if err != nil {
			return nil, err
		}
		data, mode, err := reader.ReadLiveFile(path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			drifted[record.Destination] = true
			continue
		case err != nil:
			return nil, fmt.Errorf("apply: read live file %s: %w", record.Destination, err)
		}
		if hashFile(data) != record.SHA256 || uint32(mode.Perm()) != record.Mode {
			drifted[record.Destination] = true
		}
	}
	return drifted, nil
}
