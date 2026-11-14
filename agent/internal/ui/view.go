package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"bittern.invalid/agent/internal/status"
)

func ptrString(value *string) string {
	if value == nil {
		return "Unknown"
	}
	return *value
}

func ptrInt(value *int) string {
	if value == nil {
		return "Unknown"
	}
	return strconv.Itoa(*value)
}

func ptrInt64(value *int64) string {
	if value == nil {
		return "Unknown"
	}
	return strconv.FormatInt(*value, 10)
}

func ptrBool(value *bool) string {
	if value == nil {
		return "Unknown"
	}
	return yesno(*value)
}

func ptrTime(value *time.Time) string {
	if value == nil {
		return "Unknown"
	}
	return datetime(*value)
}

func yesno(value bool) string {
	if value {
		return "Yes"
	}
	return "No"
}

func datetime(value time.Time) string {
	return value.UTC().Format("2006-01-02 15:04:05")
}

func bytesPtr(value *uint64) string {
	if value == nil {
		return "Unknown"
	}
	return humanBytes(*value)
}

func humanBytes(value uint64) string {
	if value == 0 {
		return "0 B"
	}
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	size := float64(value)
	unit := 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	formatted := fmt.Sprintf("%.1f", size)
	formatted = strings.TrimSuffix(formatted, ".0")
	return formatted + " " + units[unit]
}

func hasError(errors map[string]string, field string) bool {
	return errors[field] != ""
}

func overallLabel(state status.State) string {
	switch state {
	case status.StateBooting:
		return "Booting"
	case status.StateReady:
		return "Ready"
	case status.StateDegraded:
		return "Degraded"
	case status.StateUpdating:
		return "Updating"
	case status.StateFailed:
		return "Failed"
	default:
		return "Unknown"
	}
}

func sectionLabel(state status.SectionState) string {
	switch state {
	case status.SectionOK:
		return "OK"
	case status.SectionDegraded:
		return "Degraded"
	case status.SectionFailed:
		return "Failed"
	case status.SectionUnknown:
		return "Unknown"
	default:
		return "Unknown"
	}
}
