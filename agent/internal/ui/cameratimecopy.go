package ui

import (
	"strings"

	"bittern.invalid/agent/internal/status"
)

// cameraTimeLabel is the badge label for one camera's clock. It stays plain;
// the mechanism belongs in technical details.
func cameraTimeLabel(state status.CameraTimeState) string {
	switch state {
	case status.CameraTimeOK:
		return "Clock checked"
	case status.CameraTimeDrifted:
		return "Clock off"
	case status.CameraTimeRefused:
		return "Clock refused"
	case status.CameraTimeUnreachable:
		return "Camera offline"
	default:
		return "Clock not set"
	}
}

// cameraTimeClass maps the camera clock state onto the shared badge classes.
func cameraTimeClass(state status.CameraTimeState) string {
	switch state {
	case status.CameraTimeOK:
		return "ok"
	case status.CameraTimeNeverSynchronised:
		return "unknown"
	default:
		return "degraded"
	}
}

// cameraTimePrimaryCopy is the owner sentence for one camera clock state. It
// follows ADR 0035 section 7 and never names NTP, ONVIF, or a POSIX zone.
func cameraTimePrimaryCopy(section status.CameraTimeSection) string {
	switch section.State {
	case status.CameraTimeOK:
		return "This camera's clock is set by the appliance."
	case status.CameraTimeDrifted:
		if section.OffsetMilliseconds != nil {
			direction := "behind"
			if *section.OffsetMilliseconds > 0 {
				direction = "ahead"
			}
			return "This camera's clock is " + offsetPhrase(section.OffsetMilliseconds) + " " + direction + ". Bittern will correct it at the next check."
		}
		return "This camera's clock differs from the appliance. Bittern will correct it at the next check."
	case status.CameraTimeRefused:
		return "This camera will not let Bittern set its clock. Set the time on the camera itself, or check the camera's sign-in."
	case status.CameraTimeUnreachable:
		return "Bittern cannot reach this camera to check its clock."
	default:
		return "Bittern has not set this camera's clock yet."
	}
}

// cameraTimeNextAction is the next step for one camera clock state.
func cameraTimeNextAction(state status.CameraTimeState) string {
	switch state {
	case status.CameraTimeOK:
		return ""
	case status.CameraTimeNeverSynchronised:
		return "None yet; the next check will try."
	case status.CameraTimeDrifted:
		return "None if it corrects itself; otherwise check the camera."
	case status.CameraTimeRefused:
		return "Use the camera's own settings."
	case status.CameraTimeUnreachable:
		return "Check the camera's power and connection."
	default:
		return "None yet; the next check will try."
	}
}

// cameraTimeMechanismLabel names the detected mechanism in technical details.
func cameraTimeMechanismLabel(mechanism string) string {
	switch mechanism {
	case status.CameraTimeMechanismNTP:
		return "NTP"
	case status.CameraTimeMechanismPush:
		return "Pushed time"
	case status.CameraTimeMechanismNone:
		return "Time setting refused"
	default:
		return "Not detected"
	}
}

// cameraTimeZoneLabel is the technical-details name for the zone tier a camera
// kept. The tier is derived state, never a product setting.
func cameraTimeZoneLabel(tier string) string {
	switch tier {
	case status.CameraZoneTierName:
		return "Zone name"
	case status.CameraZoneTierPOSIX:
		return "POSIX rule"
	case status.CameraZoneTierOffset:
		return "Fixed offset"
	case status.CameraZoneTierCamera:
		return "Camera's own zone"
	case status.CameraZoneTierNone:
		return "Not set"
	default:
		return "Not detected"
	}
}

// cameraTimeZoneCopy is the owner sentence for the overlay zone. It is
// deliberately separate from the clock sentence: a camera can keep the right
// UTC clock and still burn the wrong local time into its picture.
func cameraTimeZoneCopy(section status.CameraTimeSection) string {
	if section.ZoneTier != status.CameraZoneTierCamera && section.ZoneTier != status.CameraZoneTierNone && !section.ZoneVerified {
		return "The camera accepted the time zone, but Bittern could not confirm that its overlay uses it."
	}
	switch section.ZoneTier {
	case status.CameraZoneTierName:
		return "The overlay uses the camera's own daylight-saving rules for " + zoneName(section.Zone) + "."
	case status.CameraZoneTierPOSIX:
		return "The overlay carries the daylight-saving rule, so the camera changes its own label at the transition."
	case status.CameraZoneTierOffset:
		return "The overlay uses a fixed offset that Bittern re-applies at each daylight-saving change."
	case status.CameraZoneTierCamera:
		if section.ZoneVerified {
			return "The camera kept its own zone, which already matches the appliance."
		}
		return "The camera refused the overlay zone. Its picture may show the wrong local time."
	case status.CameraZoneTierNone:
		return "Bittern could not set the overlay zone."
	default:
		return "Bittern has not checked the overlay zone yet."
	}
}

func zoneName(zone string) string {
	if strings.TrimSpace(zone) == "" {
		return "the appliance zone"
	}
	return zone
}
