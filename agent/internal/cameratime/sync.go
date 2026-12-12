package cameratime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"bittern.invalid/agent/internal/onvif"
	"bittern.invalid/agent/internal/status"
	"bittern.invalid/agent/internal/timezone"
)

const (
	// DefaultDriftThreshold is the write and drift boundary from ADR 0035
	// section 5: a camera is corrected when its UTC differs from the appliance
	// by more than two seconds. It is deliberately not a model-specific value.
	DefaultDriftThreshold = 2 * time.Second

	// zoneTolerance is how far the camera's local wall clock may be from the
	// expected wall clock before the zone is treated as wrong. A camera that
	// reports only whole seconds needs a little room; an hour or a half hour is
	// far outside it.
	zoneTolerance = 2 * time.Minute
)

// Result is one camera sync outcome before the runner applies the retry
// schedule and persists it.
type Result struct {
	State              status.CameraTimeState
	Mechanism          string
	NTP                bool
	Push               bool
	AdvertisesNTP      bool
	Zone               string
	ZoneTier           string
	ZoneVerified       bool
	ZoneDetail         string
	OffsetMilliseconds *int64
	CheckedAt          time.Time
	LastSynchronised   *time.Time
	Detail             string
	Detected           bool
}

// Syncer performs one bounded detection and correction for a camera. It does
// not schedule or retry; the runner owns those bounds.
type Syncer struct {
	Location       *time.Location
	ZoneName       string
	NTPServer      string
	DriftThreshold time.Duration
	Now            func() time.Time
}

// NewSyncer applies the ADR defaults. zoneName is the IANA name from
// appliance.yaml. The location and the name must describe the same zone.
func NewSyncer(location *time.Location, zoneName, ntpServer string) *Syncer {
	if strings.TrimSpace(zoneName) == "" {
		zoneName = timezone.IANAName(location)
	}
	return &Syncer{
		Location:       location,
		ZoneName:       zoneName,
		NTPServer:      ntpServer,
		DriftThreshold: DefaultDriftThreshold,
		Now:            time.Now,
	}
}

// Sync runs the preferred mechanism first and falls back to the pushed time.
// A cached detection avoids repeating writes when the camera is already
// correct. Every failure is a result, not a panic or a blocked adoption.
func (s *Syncer) Sync(ctx context.Context, device *onvif.Device, cameraID, address string, cached *status.CameraTimeHealth, now time.Time) Result {
	if now.IsZero() {
		if s.Now != nil {
			now = s.Now()
		} else {
			now = time.Now()
		}
	}
	now = now.UTC()
	threshold := s.DriftThreshold
	if threshold <= 0 {
		threshold = DefaultDriftThreshold
	}
	if cached == nil || cached.Address == "" || cached.Address != address || cached.Mechanism == "" {
		return s.detect(ctx, device, now, threshold)
	}
	return s.withCache(ctx, device, now, threshold, cached)
}

func (s *Syncer) detect(ctx context.Context, device *onvif.Device, now time.Time, threshold time.Duration) Result {
	clock, clockErr := device.Clock(ctx)
	if clockErr != nil && onvif.IsUnreachable(clockErr) {
		return resultForError(clockErr, now)
	}
	result := Result{
		CheckedAt: now,
		Mechanism: status.CameraTimeMechanismNone,
	}
	if clockErr != nil {
		// The camera answered but would not give its time without a sign-in.
		// Continue with the appliance clock; a rejected timestamp is then
		// reported as a refusal rather than skipping the attempt entirely.
		result.Detail = "The camera did not return its time without a sign-in."
	}
	capabilities, err := device.Capabilities(ctx)
	if err != nil {
		return resultForError(err, now)
	}
	result.Detected = true
	result.AdvertisesNTP = capabilities.NetworkKnown && capabilities.NTP > 0

	var ntpDetail, pushDetail string
	var ntpZone, pushZone zoneResult
	var ntpOK, pushOK bool
	if result.AdvertisesNTP {
		ntpOK, ntpZone, ntpDetail = s.tryNTP(ctx, device, clock, threshold, now, "")
	}
	if ntpZone.Tier == "" {
		ntpZone.Tier = status.CameraZoneTierNone
	}
	// Detect the push capability even when NTP works, so the cached result can
	// say both. This write is restored to NTP below.
	pushOK, pushZone, pushDetail = s.tryPush(ctx, device, clock, now, threshold, "")
	if pushZone.Tier == "" {
		pushZone.Tier = status.CameraZoneTierNone
	}

	if ntpOK {
		// A push attempt can leave a camera in manual mode. Restore the
		// preferred mode with the zone tier that NTP actually accepted.
		restored, restoreZone, restoreDetail := s.tryNTP(ctx, device, clock, threshold, now, ntpZone.Tier)
		if restored {
			result.NTP = true
			result.Push = pushOK
			result.Mechanism = status.CameraTimeMechanismNTP
			result.Zone = restoreZone.Value
			result.ZoneTier = restoreZone.Tier
			result.ZoneVerified = restoreZone.Verified
			result.ZoneDetail = restoreZone.Detail
			return s.finishNTP(ctx, device, now, threshold, result, ntpDetail, false)
		}
		ntpOK = false
		ntpDetail = joinDetail(ntpDetail, restoreDetail)
	}
	if pushOK {
		result.NTP = ntpOK
		result.Push = true
		result.Mechanism = status.CameraTimeMechanismPush
		result.Zone = pushZone.Value
		result.ZoneTier = pushZone.Tier
		result.ZoneVerified = pushZone.Verified
		result.ZoneDetail = pushZone.Detail
		return s.finishPush(ctx, device, now, threshold, result, pushDetail, false)
	}

	result.State = status.CameraTimeRefused
	result.NTP = false
	result.Push = false
	result.ZoneTier = status.CameraZoneTierNone
	result.Detail = refusalDetail(ntpDetail, pushDetail)
	if result.ZoneDetail == "" {
		result.ZoneDetail = fmt.Sprintf(
			"Bittern tried %s, but the camera refused the clock, so the overlay shows whatever the camera keeps.",
			attemptedPhrase(zoneValues(s.zonePlans(now, ""))),
		)
	}
	return result
}

func (s *Syncer) withCache(ctx context.Context, device *onvif.Device, now time.Time, threshold time.Duration, cached *status.CameraTimeHealth) Result {
	clock, err := device.Clock(ctx)
	if err != nil {
		result := resultForError(err, now)
		copyCached(&result, cached)
		return result
	}
	if !clock.ValidUTC() {
		result := Result{
			State:     status.CameraTimeUnreachable,
			Mechanism: cached.Mechanism,
			NTP:       cached.NTP,
			Push:      cached.Push,
			CheckedAt: now,
			Detail:    "The camera did not return a usable time.",
		}
		copyCached(&result, cached)
		return result
	}
	result := Result{
		Mechanism:        cached.Mechanism,
		NTP:              cached.NTP,
		Push:             cached.Push,
		AdvertisesNTP:    cached.AdvertisesNTP,
		Zone:             cached.Zone,
		ZoneTier:         cached.ZoneTier,
		ZoneVerified:     cached.ZoneVerified,
		ZoneDetail:       cached.ZoneDetail,
		CheckedAt:        now,
		LastSynchronised: cached.LastSynchronised,
	}
	delta := clock.UTCTime.Sub(now)
	result.OffsetMilliseconds = offsetMilliseconds(delta)

	switch cached.Mechanism {
	case status.CameraTimeMechanismNTP:
		if strings.EqualFold(clock.Type, "NTP") && absDuration(delta) <= threshold {
			if s.cachedZoneSatisfied(clock, cached, now) {
				result.State = status.CameraTimeOK
				result.LastSynchronised = timePointer(now)
				return result
			}
		}
		// A camera that reported NTP but is not keeping time, or whose zone
		// changed, is re-activated. This is the only periodic write in NTP mode.
		applied, zone, detail := s.tryNTP(ctx, device, clock, threshold, now, cached.ZoneTier)
		if applied {
			result.Mechanism = status.CameraTimeMechanismNTP
			result.NTP = true
			applyZone(&result, zone)
			return s.finishNTP(ctx, device, now, threshold, result, detail, true)
		}
		if cached.Push {
			pushed, pushZone, pushDetail := s.tryPush(ctx, device, clock, now, threshold, cached.ZoneTier)
			if pushed {
				result.Mechanism = status.CameraTimeMechanismPush
				result.NTP = false
				result.Push = true
				applyZone(&result, pushZone)
				return s.finishPush(ctx, device, now, threshold, result, pushDetail, false)
			}
			return failureResult(joinDetail(detail, pushDetail), cached, now)
		}
		return failureResult(detail, cached, now)
	case status.CameraTimeMechanismPush:
		current := s.planForTier(cached.ZoneTier, now)
		if strings.EqualFold(clock.Type, "Manual") && absDuration(delta) <= threshold {
			if s.cachedZoneSatisfied(clock, cached, now) {
				result.State = status.CameraTimeOK
				result.Zone = current.Value
				result.LastSynchronised = timePointer(now)
				return result
			}
		}
		if strings.EqualFold(clock.Type, "NTP") && absDuration(delta) <= threshold {
			// The camera changed mode outside Bittern and is keeping time. Set
			// the preferred zone back through the NTP path so the overlay is
			// not left in the camera's own zone.
			applied, zone, detail := s.tryNTP(ctx, device, clock, threshold, now, cached.ZoneTier)
			if applied {
				result.Mechanism = status.CameraTimeMechanismNTP
				result.NTP = true
				result.Push = false
				applyZone(&result, zone)
				return s.finishNTP(ctx, device, now, threshold, result, detail, false)
			}
		}
		pushed, zone, detail := s.tryPush(ctx, device, clock, now, threshold, cached.ZoneTier)
		if pushed {
			result.Mechanism = status.CameraTimeMechanismPush
			result.Zone = current.Value
			applyZone(&result, zone)
			return s.finishPush(ctx, device, now, threshold, result, detail, true)
		}
		if cached.NTP {
			applied, ntpZone, ntpDetail := s.tryNTP(ctx, device, clock, threshold, now, cached.ZoneTier)
			if applied {
				result.Mechanism = status.CameraTimeMechanismNTP
				result.NTP = true
				result.Push = false
				applyZone(&result, ntpZone)
				return s.finishNTP(ctx, device, now, threshold, result, ntpDetail, false)
			}
			return failureResult(joinDetail(detail, ntpDetail), cached, now)
		}
		return failureResult(detail, cached, now)
	case status.CameraTimeMechanismNone:
		result.State = status.CameraTimeRefused
		result.Detail = "This camera will not let Bittern set its clock."
		return result
	default:
		return s.detect(ctx, device, now, threshold)
	}
}

// cachedZoneSatisfied is the cheap read-only check. A camera that reports its
// local time is compared with the appliance wall clock. A camera that reports
// only the zone string is compared with the value Bittern sent. A camera that
// reports neither is given the benefit of the doubt: there is no evidence to
// justify another write.
func (s *Syncer) cachedZoneSatisfied(clock onvif.Clock, cached *status.CameraTimeHealth, now time.Time) bool {
	plan := s.planForTier(cached.ZoneTier, now)
	if cached.ZoneTier == status.CameraZoneTierPOSIX || cached.ZoneTier == status.CameraZoneTierOffset {
		if cached.Zone != "" && cached.Zone != plan.Value {
			// The rule or the offset in force changed. Re-apply even when the
			// camera's current wall clock happens to look right.
			return false
		}
	}
	if clock.ValidLocal() {
		matched, _ := zoneMatches(clock, clock, plan, s.Location, now)
		return matched
	}
	if text := strings.TrimSpace(clock.TimeZone); text != "" {
		if strings.EqualFold(text, strings.TrimSpace(plan.Value)) {
			return true
		}
		if cached.ZoneTier == status.CameraZoneTierCamera {
			return true
		}
		return false
	}
	return true
}

// tryNTP sets the appliance NTP server, then tries the zone tiers in order.
// It returns true when the camera is in NTP mode and its clock is usable; the
// zone outcome says which tier the camera kept.
func (s *Syncer) tryNTP(ctx context.Context, device *onvif.Device, before onvif.Clock, threshold time.Duration, now time.Time, preferred string) (bool, zoneResult, string) {
	if strings.TrimSpace(s.NTPServer) == "" {
		return false, zoneResult{Tier: status.CameraZoneTierNone}, "the appliance camera address is not available for NTP"
	}
	if err := device.SetNTP(ctx, s.NTPServer); err != nil {
		return false, zoneResult{Tier: status.CameraZoneTierNone}, errorText(err)
	}
	plans := s.zonePlans(now, preferred)
	attempted := make([]string, 0, len(plans))
	var lastDetail string
	ntpReached := false
	for _, plan := range plans {
		attempted = append(attempted, plan.Value)
		setErr := device.SetNTPMode(ctx, plan.Value, plan.DaylightSavings)
		verified, readErr := device.Clock(ctx)
		if readErr != nil {
			lastDetail = errorText(readErr)
			continue
		}
		if !strings.EqualFold(verified.Type, "NTP") {
			if setErr != nil {
				lastDetail = errorText(setErr)
			} else {
				lastDetail = "the camera did not keep NTP mode"
			}
			continue
		}
		ntpReached = true
		changed := !verified.UTCTime.Equal(before.UTCTime) ||
			!strings.EqualFold(before.Type, verified.Type) ||
			!strings.EqualFold(before.TimeZone, verified.TimeZone)
		if setErr != nil && !changed {
			lastDetail = errorText(setErr)
			continue
		}
		if setErr != nil {
			// Some cameras apply the mode change but report an error. The
			// read-back is the evidence; a fault after acceptance is a note,
			// not a refusal.
			lastDetail = "the camera reported an error after accepting NTP mode"
		}
		matched, known := zoneMatches(verified, before, plan, s.Location, now)
		switch {
		case known && matched:
			return true, zoneResult{Tier: plan.Tier, Value: plan.Value, Verified: true}, lastDetail
		case !known:
			return true, zoneResult{
				Tier:     plan.Tier,
				Value:    plan.Value,
				Verified: false,
				Detail:   "The camera accepted the time zone but did not report its local time, so Bittern cannot confirm the overlay.",
			}, lastDetail
		default:
			lastDetail = fmt.Sprintf("the camera kept %s instead of %s", zoneText(verified.TimeZone), plan.Value)
		}
	}
	if !ntpReached {
		// Some cameras reject every TimeZone value but accept NTP mode when the
		// optional element is omitted. Try the camera's own zone (or no zone)
		// once before giving up on the clock path.
		if err := device.SetNTPMode(ctx, before.TimeZone, before.DaylightSavings); err == nil {
			if verified, readErr := device.Clock(ctx); readErr == nil && strings.EqualFold(verified.Type, "NTP") {
				ntpReached = true
			}
		}
	}
	if ntpReached {
		// The clock path works but no tier changed the zone. Put the camera's
		// own zone back so the clock source stays NTP; the overlay is then the
		// camera's, not the appliance's.
		restoreErr := device.SetNTPMode(ctx, before.TimeZone, before.DaylightSavings)
		verified := s.cameraZoneMatches(before.TimeZone, now)
		detail := fmt.Sprintf(
			"The camera kept its own time zone%s. Bittern tried %s. The recording clock is correct, but the burned-in overlay may show the wrong local time.",
			zoneSuffix(before.TimeZone), attemptedPhrase(attempted),
		)
		if verified {
			detail = fmt.Sprintf(
				"The camera kept its own time zone%s, which already matches the appliance. The overlay is correct.",
				zoneSuffix(before.TimeZone),
			)
		}
		zone := zoneResult{
			Tier:     status.CameraZoneTierCamera,
			Value:    before.TimeZone,
			Verified: verified,
			Detail:   detail,
		}
		if restoreErr != nil {
			lastDetail = joinDetail(lastDetail, errorText(restoreErr))
		}
		return true, zone, lastDetail
	}
	if lastDetail == "" {
		lastDetail = "the camera would not accept NTP mode"
	}
	return false, zoneResult{Tier: status.CameraZoneTierNone}, lastDetail
}

// tryPush pushes the UTC instant with the zone tiers in order. It returns true
// when the camera accepted a manual time within the drift threshold.
func (s *Syncer) tryPush(ctx context.Context, device *onvif.Device, before onvif.Clock, now time.Time, threshold time.Duration, preferred string) (bool, zoneResult, string) {
	plans := s.zonePlans(now, preferred)
	attempted := make([]string, 0, len(plans))
	var lastDetail string
	for _, plan := range plans {
		attempted = append(attempted, plan.Value)
		setErr := device.SetManualTimeWithDST(ctx, plan.Value, plan.DaylightSavings, now)
		verified, readErr := device.Clock(ctx)
		if readErr != nil {
			if setErr != nil {
				lastDetail = errorText(setErr)
			} else {
				lastDetail = errorText(readErr)
			}
			continue
		}
		if !strings.EqualFold(verified.Type, "Manual") {
			if setErr != nil {
				lastDetail = errorText(setErr)
			} else {
				lastDetail = "the camera did not keep the pushed time"
			}
			continue
		}
		delta := verified.UTCTime.Sub(now)
		if absDuration(delta) > threshold {
			lastDetail = fmt.Sprintf("the camera clock is %s from the appliance after the push", durationPhrase(delta))
			continue
		}
		changed := !verified.UTCTime.Equal(before.UTCTime) ||
			!strings.EqualFold(before.Type, verified.Type) ||
			!strings.EqualFold(before.TimeZone, verified.TimeZone)
		if setErr != nil && !changed {
			lastDetail = errorText(setErr)
			continue
		}
		if setErr != nil {
			lastDetail = "the camera reported an error after accepting the pushed time"
		}
		matched, known := zoneMatches(verified, before, plan, s.Location, now)
		switch {
		case known && matched:
			return true, zoneResult{Tier: plan.Tier, Value: plan.Value, Verified: true}, lastDetail
		case !known:
			return true, zoneResult{
				Tier:     plan.Tier,
				Value:    plan.Value,
				Verified: false,
				Detail:   "The camera accepted the time zone but did not report its local time, so Bittern cannot confirm the overlay.",
			}, lastDetail
		default:
			lastDetail = fmt.Sprintf("the camera kept %s instead of %s", zoneText(verified.TimeZone), plan.Value)
		}
	}
	// No tier changed the zone. Keep the clock correct in manual mode with the
	// camera's own zone, and report the overlay as the remaining defect.
	if err := device.SetManualTimeWithDST(ctx, before.TimeZone, before.DaylightSavings, now); err == nil {
		if verified, readErr := device.Clock(ctx); readErr == nil && strings.EqualFold(verified.Type, "Manual") && absDuration(verified.UTCTime.Sub(now)) <= threshold {
			verified := s.cameraZoneMatches(before.TimeZone, now)
			detail := fmt.Sprintf(
				"The camera kept its own time zone%s. Bittern tried %s. The clock is correct, but the burned-in overlay may show the wrong local time.",
				zoneSuffix(before.TimeZone), attemptedPhrase(attempted),
			)
			if verified {
				detail = fmt.Sprintf(
					"The camera kept its own time zone%s, which already matches the appliance. The overlay is correct.",
					zoneSuffix(before.TimeZone),
				)
			}
			return true, zoneResult{
				Tier:     status.CameraZoneTierCamera,
				Value:    before.TimeZone,
				Verified: verified,
				Detail:   detail,
			}, lastDetail
		}
	}
	if lastDetail == "" {
		lastDetail = "the camera would not accept the pushed time"
	}
	return false, zoneResult{Tier: status.CameraZoneTierNone}, lastDetail
}

func (s *Syncer) finishNTP(ctx context.Context, device *onvif.Device, now time.Time, threshold time.Duration, result Result, detail string, alreadySynced bool) Result {
	clock, err := device.Clock(ctx)
	if err != nil {
		return failureResult(errorText(err), nil, now)
	}
	delta := clock.UTCTime.Sub(now)
	result.CheckedAt = now
	result.OffsetMilliseconds = offsetMilliseconds(delta)
	if strings.EqualFold(clock.Type, "NTP") && absDuration(delta) <= threshold {
		result.State = status.CameraTimeOK
		result.LastSynchronised = timePointer(now)
		if detail != "" {
			result.Detail = detail
		}
		return result
	}
	if alreadySynced {
		result.State = status.CameraTimeDrifted
		result.Detail = "The camera is set to take its time from the appliance but its clock has not caught up yet."
	} else {
		result.State = status.CameraTimeNeverSynchronised
		result.Detail = "The camera is set to take its time from the appliance. The next check will confirm it."
	}
	if detail != "" {
		result.Detail = joinDetail(result.Detail, detail)
	}
	return result
}

func (s *Syncer) finishPush(ctx context.Context, device *onvif.Device, now time.Time, threshold time.Duration, result Result, detail string, wrote bool) Result {
	clock, err := device.Clock(ctx)
	if err != nil {
		return failureResult(errorText(err), nil, now)
	}
	delta := clock.UTCTime.Sub(now)
	result.CheckedAt = now
	result.OffsetMilliseconds = offsetMilliseconds(delta)
	if absDuration(delta) <= threshold {
		result.State = status.CameraTimeOK
		result.LastSynchronised = timePointer(now)
		if detail != "" {
			result.Detail = detail
		}
		return result
	}
	if wrote {
		result.State = status.CameraTimeDrifted
		result.Detail = fmt.Sprintf("The camera clock is %s from the appliance after the push.", durationPhrase(delta))
	} else {
		result.State = status.CameraTimeDrifted
		result.Detail = fmt.Sprintf("The camera clock is %s from the appliance.", durationPhrase(delta))
	}
	if detail != "" {
		result.Detail = joinDetail(result.Detail, detail)
	}
	return result
}

func resultForError(err error, now time.Time) Result {
	result := Result{CheckedAt: now, Mechanism: status.CameraTimeMechanismNone, ZoneTier: status.CameraZoneTierNone}
	if onvif.IsAuthentication(err) {
		result.State = status.CameraTimeRefused
		result.Detail = "The camera rejected Bittern's sign-in. Check the camera's sign-in or set the time on the camera itself."
		return result
	}
	if onvif.IsUnreachable(err) {
		result.State = status.CameraTimeUnreachable
		result.Detail = "Bittern cannot reach this camera to check its clock."
		return result
	}
	result.State = status.CameraTimeRefused
	result.Detail = "This camera will not let Bittern set its clock."
	return result
}

func failureResult(detail string, cached *status.CameraTimeHealth, now time.Time) Result {
	result := Result{CheckedAt: now, State: status.CameraTimeRefused, Detail: strings.TrimSpace(detail), Mechanism: status.CameraTimeMechanismNone, ZoneTier: status.CameraZoneTierNone}
	if cached != nil {
		result.Mechanism = cached.Mechanism
		result.NTP = cached.NTP
		result.Push = cached.Push
		result.AdvertisesNTP = cached.AdvertisesNTP
		result.Zone = cached.Zone
		result.ZoneTier = cached.ZoneTier
		result.ZoneVerified = cached.ZoneVerified
		result.ZoneDetail = cached.ZoneDetail
		result.LastSynchronised = cached.LastSynchronised
	}
	if result.Detail == "" {
		result.Detail = "This camera will not let Bittern set its clock."
	}
	return result
}

func copyCached(result *Result, cached *status.CameraTimeHealth) {
	result.Mechanism = cached.Mechanism
	result.NTP = cached.NTP
	result.Push = cached.Push
	result.AdvertisesNTP = cached.AdvertisesNTP
	result.Zone = cached.Zone
	result.ZoneTier = cached.ZoneTier
	result.ZoneVerified = cached.ZoneVerified
	result.ZoneDetail = cached.ZoneDetail
	result.LastSynchronised = cached.LastSynchronised
}

func applyZone(result *Result, zone zoneResult) {
	result.Zone = zone.Value
	result.ZoneTier = zone.Tier
	result.ZoneVerified = zone.Verified
	if zone.Detail != "" {
		result.ZoneDetail = zone.Detail
	}
}

func refusalDetail(ntpDetail, pushDetail string) string {
	parts := make([]string, 0, 2)
	if strings.TrimSpace(ntpDetail) != "" {
		parts = append(parts, strings.TrimSpace(ntpDetail))
	}
	if strings.TrimSpace(pushDetail) != "" && strings.TrimSpace(pushDetail) != strings.TrimSpace(ntpDetail) {
		parts = append(parts, strings.TrimSpace(pushDetail))
	}
	if len(parts) == 0 {
		return "This camera will not let Bittern set its clock."
	}
	return "This camera will not let Bittern set its clock: " + strings.Join(parts, "; ")
}

func joinDetail(left, right string) string {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	switch {
	case left == "":
		return right
	case right == "":
		return left
	default:
		return left + " " + right
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func offsetMilliseconds(delta time.Duration) *int64 {
	value := int64(delta / time.Millisecond)
	return &value
}

func absDuration(value time.Duration) time.Duration {
	if value < 0 {
		return -value
	}
	return value
}

func durationPhrase(value time.Duration) string {
	absolute := absDuration(value)
	switch {
	case absolute < time.Second:
		return "less than a second"
	case absolute < time.Minute:
		return fmt.Sprintf("about %d seconds", int64((absolute+time.Second/2)/time.Second))
	case absolute < time.Hour:
		return fmt.Sprintf("about %d minutes", int64((absolute+time.Minute/2)/time.Minute))
	default:
		return fmt.Sprintf("about %d hours", int64((absolute+time.Hour/2)/time.Hour))
	}
}

func timePointer(value time.Time) *time.Time {
	utc := value.UTC()
	return &utc
}
