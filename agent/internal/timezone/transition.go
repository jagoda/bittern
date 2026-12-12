package timezone

import (
	"fmt"
	"time"
)

// Transition is one change of UTC offset in an IANA zone. At is the instant
// the new offset takes effect, Before and After are the offsets in seconds east
// of UTC, and the names are the abbreviations the database reports on each side.
type Transition struct {
	At            time.Time
	BeforeSeconds int
	AfterSeconds  int
	BeforeName    string
	AfterName     string
}

// NextTransition returns the next offset change strictly after the given
// instant, or false when the zone has no change in the next three years. A
// zone with no daylight saving has no transition. The search is bounded so a
// corrupt or unusual location cannot make a caller loop forever.
func NextTransition(location *time.Location, after time.Time) (time.Time, bool) {
	if location == nil {
		return time.Time{}, false
	}
	start := after.UTC()
	end := start.AddDate(3, 0, 0)
	return findTransition(location, start, end)
}

// TransitionsBetween returns every offset change in the half-open interval
// [start, end). It is used by tests and by the POSIX rule generator.
func TransitionsBetween(location *time.Location, start, end time.Time) []Transition {
	if location == nil || !end.After(start) {
		return nil
	}
	var transitions []Transition
	cursor := start.UTC()
	for {
		at, ok := findTransition(location, cursor, end)
		if !ok {
			return transitions
		}
		before := at.Add(-time.Second).In(location)
		after := at.In(location)
		_, beforeSeconds := before.Zone()
		_, afterSeconds := after.Zone()
		beforeName, _ := before.Zone()
		afterName, _ := after.Zone()
		transitions = append(transitions, Transition{
			At:            at,
			BeforeSeconds: beforeSeconds,
			AfterSeconds:  afterSeconds,
			BeforeName:    beforeName,
			AfterName:     afterName,
		})
		cursor = at.Add(time.Second)
	}
}

// findTransition scans in bounded steps and then bisects the step that contains
// the change. A six hour step is smaller than every real DST interval, so a
// normal rule cannot hide two changes inside one step.
func findTransition(location *time.Location, start, end time.Time) (time.Time, bool) {
	cursor := start.UTC()
	_, offset := cursor.In(location).Zone()
	const step = 6 * time.Hour
	for {
		next := cursor.Add(step)
		if next.After(end) {
			next = end
		}
		_, nextOffset := next.In(location).Zone()
		if nextOffset != offset {
			low, high := cursor, next
			for high.Sub(low) > time.Second {
				mid := low.Add(high.Sub(low) / 2)
				_, midOffset := mid.In(location).Zone()
				if midOffset == offset {
					low = mid
				} else {
					high = mid
				}
			}
			return high.UTC().Truncate(time.Second), true
		}
		if !next.Before(end) {
			return time.Time{}, false
		}
		cursor, offset = next, nextOffset
	}
}

// POSIXRule returns a POSIX TZ string that carries the zone's daylight saving
// rule, for example "CET-1CEST,M3.5.0,M10.5.0/3". It returns false when the
// zone has no daylight saving or when its transitions in the chosen year do not
// fit the two-rule POSIX form. A false result is not an error: the caller uses
// a fixed offset instead.
//
// The rule is derived from the tz database, not from a hand-written table. The
// year is the year of at in UTC. A zone whose rules change after that year keeps
// the generated rule only until the camera or the appliance reloads the
// database; the caller records the rule it sent so a later change can reapply.
func POSIXRule(location *time.Location, at time.Time) (string, bool) {
	if location == nil {
		return "", false
	}
	year := at.UTC().Year()
	transitions := TransitionsBetween(
		location,
		time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC),
		time.Date(year+1, time.January, 1, 0, 0, 0, 0, time.UTC),
	)
	if len(transitions) != 2 {
		return "", false
	}
	var spring, fall *Transition
	for index := range transitions {
		transition := &transitions[index]
		switch {
		case transition.AfterSeconds > transition.BeforeSeconds:
			spring = transition
		case transition.AfterSeconds < transition.BeforeSeconds:
			fall = transition
		}
	}
	if spring == nil || fall == nil {
		return "", false
	}
	standard := spring.BeforeSeconds
	daylight := spring.AfterSeconds
	if fall.AfterSeconds != standard {
		// A zone that does not return to the same standard offset is not a
		// two-rule zone; a fixed offset is the honest fallback.
		return "", false
	}
	standardName := posixName(spring.BeforeName)
	daylightName := posixName(spring.AfterName)
	standardPart := standardName + posixOffset(standard)
	daylightPart := daylightName
	if daylight != standard+3600 {
		// POSIX assumes a one hour daylight shift when the dst offset is
		// omitted. Every other shift, including Lord Howe's 30 minutes, is
		// written explicitly.
		daylightPart += posixOffset(daylight)
	}
	startRule := posixDateRule(location, spring.At)
	endRule := posixDateRule(location, fall.At)
	if startRule == "" || endRule == "" {
		return "", false
	}
	return standardPart + daylightPart + "," + startRule + "," + endRule, true
}

// posixDateRule formats one transition as an M month.week.weekday rule. The
// time is the wall clock on the side of the transition that POSIX defines: the
// start is in standard time and the end is in daylight time. A transition at
// 02:00 is written as M3.5.0/2, not as the 03:00 value after the jump.
func posixDateRule(location *time.Location, at time.Time) string {
	before := at.Add(-time.Second).In(location)
	year, month, day := before.Date()
	hour, minute, second := before.Clock()
	// Add the missing second in a neutral location so the wall components
	// reach 02:00:00 rather than jumping to 03:00:00 through the new offset.
	wall := time.Date(year, month, day, hour, minute, second, 0, time.UTC).Add(time.Second)
	monthNumber := int(wall.Month())
	lastDay := time.Date(wall.Year(), wall.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	week := (wall.Day()-1)/7 + 1
	if wall.Day()+7 > lastDay {
		week = 5
	}
	timePart := ""
	if wall.Hour() != 2 || wall.Minute() != 0 || wall.Second() != 0 {
		timePart = "/" + posixTime(wall)
	}
	return fmt.Sprintf("M%d.%d.%d%s", monthNumber, week, int(wall.Weekday()), timePart)
}

func posixTime(value time.Time) string {
	switch {
	case value.Second() != 0:
		return fmt.Sprintf("%d:%02d:%02d", value.Hour(), value.Minute(), value.Second())
	case value.Minute() != 0:
		return fmt.Sprintf("%d:%02d", value.Hour(), value.Minute())
	default:
		return fmt.Sprintf("%d", value.Hour())
	}
}
