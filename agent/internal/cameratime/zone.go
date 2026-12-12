package cameratime

import (
	"strings"
	"time"

	"bittern.invalid/agent/internal/onvif"
	"bittern.invalid/agent/internal/status"
	"bittern.invalid/agent/internal/timezone"
)

// zonePlan is one ONVIF time-zone shape to try. The tiers are tried in order:
// a name lets the camera use its own tz database; a POSIX rule carries the DST
// rule itself; a fixed offset is the last resort and needs a re-apply at each
// transition.
type zonePlan struct {
	Tier            string
	Value           string
	DaylightSavings bool
}

type zoneResult struct {
	Tier     string
	Value    string
	Verified bool
	Detail   string
}

func (s *Syncer) zonePlans(now time.Time, preferred string) []zonePlan {
	var plans []zonePlan
	// ONVIF DaylightSavings reports whether daylight saving is in effect at
	// the instant, not whether the device should apply a DST rule. The rule is
	// carried by the name or the POSIX string; the flag tracks now.
	daylight := s.Location != nil && now.In(s.Location).IsDST()
	if name := strings.TrimSpace(s.ZoneName); name != "" {
		plans = append(plans, zonePlan{Tier: status.CameraZoneTierName, Value: name, DaylightSavings: daylight})
	}
	if rule, ok := timezone.POSIXRule(s.Location, now); ok {
		plans = append(plans, zonePlan{Tier: status.CameraZoneTierPOSIX, Value: rule, DaylightSavings: daylight})
	}
	plans = append(plans, zonePlan{Tier: status.CameraZoneTierOffset, Value: timezone.POSIXOffset(now, s.Location), DaylightSavings: false})
	return orderPlans(plans, preferred)
}

func (s *Syncer) planForTier(tier string, now time.Time) zonePlan {
	for _, plan := range s.zonePlans(now, tier) {
		if plan.Tier == tier {
			return plan
		}
	}
	return zonePlan{Tier: tier, Value: timezone.POSIXOffset(now, s.Location)}
}

func orderPlans(plans []zonePlan, preferred string) []zonePlan {
	if strings.TrimSpace(preferred) == "" {
		return plans
	}
	ordered := make([]zonePlan, 0, len(plans))
	for _, plan := range plans {
		if plan.Tier == preferred {
			ordered = append(ordered, plan)
		}
	}
	for _, plan := range plans {
		if plan.Tier != preferred {
			ordered = append(ordered, plan)
		}
	}
	return ordered
}

// zoneMatches compares the camera's reported wall clock with the wall clock the
// plan asks for. The bool says whether the check could be made: false means the
// camera returned neither a local time nor a usable zone string.
func zoneMatches(clock, before onvif.Clock, plan zonePlan, location *time.Location, now time.Time) (bool, bool) {
	if clock.ValidLocal() {
		expected := expectedWall(plan, location, now)
		return absDuration(clock.LocalTime.Sub(expected)) <= zoneTolerance, true
	}
	text := strings.TrimSpace(clock.TimeZone)
	if text == "" {
		return false, false
	}
	if strings.EqualFold(text, strings.TrimSpace(plan.Value)) {
		return true, true
	}
	if previous := strings.TrimSpace(before.TimeZone); previous != "" && !strings.EqualFold(text, previous) {
		// The camera changed its reported zone in response to the write. It may
		// have normalised a name into a POSIX string; without a local time the
		// honest reading is "accepted, not independently confirmed".
		return false, false
	}
	return false, true
}

func expectedWall(plan zonePlan, location *time.Location, now time.Time) time.Time {
	local := now
	if plan.Tier == status.CameraZoneTierOffset {
		seconds := timezone.OffsetSeconds(now, location)
		local = now.Add(time.Duration(seconds) * time.Second)
	} else if location != nil {
		local = now.In(location)
	}
	return time.Date(
		local.Year(), local.Month(), local.Day(),
		local.Hour(), local.Minute(), local.Second(), 0, time.UTC,
	)
}

func zoneText(zone string) string {
	zone = strings.TrimSpace(zone)
	if zone == "" {
		return "its own zone"
	}
	return zone
}

func zoneSuffix(zone string) string {
	zone = strings.TrimSpace(zone)
	if zone == "" {
		return ""
	}
	return " (" + zone + ")"
}

func attemptedPhrase(values []string) string {
	if len(values) == 0 {
		return "no zone value"
	}
	return strings.Join(values, ", ")
}

func zoneValues(plans []zonePlan) []string {
	values := make([]string, 0, len(plans))
	for _, plan := range plans {
		values = append(values, plan.Value)
	}
	return values
}

func (s *Syncer) cameraZoneMatches(zone string, now time.Time) bool {
	zone = strings.TrimSpace(zone)
	if zone == "" {
		return false
	}
	for _, plan := range s.zonePlans(now, "") {
		if strings.EqualFold(zone, strings.TrimSpace(plan.Value)) {
			return true
		}
	}
	return false
}
