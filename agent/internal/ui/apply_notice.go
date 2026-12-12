package ui

import (
	"html/template"

	"bittern.invalid/agent/internal/status"
)

// applyFailureKindRecordingImage is the terminal outcome kind for a recording
// software start or download failure. It is the same value the apply
// transaction and the operation record use.
const applyFailureKindRecordingImage = "recording-image"

// applyNoticeView is the page-level banner for a terminal apply attempt that
// did not commit. The raw failure and its kind stay in Technical details; this
// view carries only owner copy.
type applyNoticeView struct {
	Class       string
	Heading     string
	Paragraphs  []string
	Attempt     template.HTML
	ActionLabel string
}

// applyNotice builds the failed or rolled-back banner from the apply outcome.
// It returns nil when the latest attempt is not terminal or when no attempt has
// completed. An older document that carries only ApplyState still renders the
// generic banner, without inventing a time or a reason.
func applyNotice(render status.RenderSection) *applyNoticeView {
	rolledBack := render.ApplyState == status.ApplyRolledBack
	if render.ApplyState != status.ApplyFailed && !rolledBack {
		return nil
	}

	view := &applyNoticeView{
		ActionLabel: "Review configuration",
	}
	if rolledBack {
		view.Class = "notice notice-degraded"
		view.Heading = "The last configuration change was undone"
	} else {
		view.Class = "alert"
		view.Heading = "The last configuration change did not finish"
	}

	switch render.ApplyFailureKind {
	case operationFailureRecordingConfig:
		if rolledBack {
			view.Paragraphs = []string{
				"Bittern saved the new configuration, but the recording service did not load the new recording settings.",
				"Bittern restored the previous configuration, so recording continues with the settings the appliance had before.",
				"Review the configuration, then apply it again.",
			}
		} else {
			view.Paragraphs = []string{
				"Bittern saved the new configuration, but the recording service did not load the new recording settings.",
				"No restore of the previous configuration is recorded, so the appliance may be running a mix of old and new settings, and recordings may not follow the settings you saved.",
				"Review the configuration, then apply it again.",
			}
		}
	case applyFailureKindRecordingImage:
		view.Paragraphs = []string{
			"Bittern could not start the recording software, so the new configuration was not applied.",
			"Recording may be stopped until the recording software is downloaded.",
			"Review the configuration, then apply it again.",
		}
	default:
		if rolledBack {
			view.Paragraphs = []string{
				"Bittern could not confirm the new configuration, so it restored the previous configuration.",
				"The change you asked for is not active, and the appliance is running the settings it had before.",
				"Review the configuration, then apply it again.",
			}
		} else {
			view.Paragraphs = []string{
				"Bittern could not confirm the new configuration, and no restore of the previous configuration is recorded.",
				"The appliance may be running a mix of old and new settings, so a change you made may not be active.",
				"Review the configuration, then apply it again.",
			}
		}
	}

	if render.ApplyFinishedAt != nil {
		view.Attempt = localTime(*render.ApplyFinishedAt)
	}
	return view
}
