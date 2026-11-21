package ui

import (
	"context"
	"fmt"
	"strings"

	"bittern.invalid/agent/internal/status"
)

// AgentChecks maps the read-only status document onto the setup checks. It is
// the production implementation. MockChecks is selected only for previews and
// tests.
type AgentChecks struct {
	Builder *status.Builder
}

// Network returns the lan0 and cam0 address and carrier state from the same
// status builder that serves the status page.
func (c AgentChecks) Network(ctx context.Context) NetworkCheck {
	return networkCheck(c.document(ctx))
}

// Storage returns the recording media state from the same status builder that
// serves the status page.
func (c AgentChecks) Storage(ctx context.Context) StorageCheck {
	return storageCheck(c.document(ctx))
}

func (c AgentChecks) document(ctx context.Context) status.Document {
	return BuilderStatusProvider{Builder: c.Builder}.Status(ctx, "")
}

func networkCheck(document status.Document) NetworkCheck {
	section := document.Sections.Network
	check := NetworkCheck{
		LANAddress: interfaceAddress(section.LAN0),
		LANCarrier: interfaceCarrier(section.LAN0),
		CAMAddress: interfaceAddress(section.CAM0),
		CAMCarrier: interfaceCarrier(section.CAM0),
	}
	if section.State != status.SectionOK && section.State != status.SectionDegraded {
		check.Detail = unavailableDetail("network", section.State, document.Reason)
		return check
	}
	check.Detail = interfaceDetail("lan0", section.LAN0) + " " + interfaceDetail("cam0", section.CAM0)
	if section.State == status.SectionDegraded {
		check.Detail = "The network check is degraded. " + check.Detail
	}
	return check
}

func storageCheck(document status.Document) StorageCheck {
	section := document.Sections.Storage
	check := StorageCheck{
		Path:    storagePath(section.Path),
		Present: section.Present,
		Free:    storageAmount(section.FreeBytes, "Unavailable"),
		Reserve: storageAmount(section.ReserveBytes, "Unknown"),
	}
	if section.State == status.SectionUnknown {
		check.Detail = unavailableDetail("storage", section.State, document.Reason)
		return check
	}

	details := make([]string, 0, 4)
	switch section.DetailState {
	case status.StorageDetailNotAttached:
		details = append(details, "The recording drive is not attached"+storageMissingMembersClause(section)+". The UI, network, and camera management still work; recording is stopped. Connect the drive and reboot, then check storage again.")
	case status.StorageDetailNotMounted:
		details = append(details, "The recording drive is attached but "+check.Path+" is not mounted. The UI, network, and camera management still work; recording is stopped. Check the fstab line and the mount, then rerun storage-setup.sh.")
	case status.StorageDetailWriteTestFailed:
		details = append(details, "The recording media is mounted but failed its write test. The UI, network, and camera management still work; recording fails until the drive is repaired or replaced.")
	case status.StorageDetailReady:
		details = append(details, "The recording drive is mounted with "+check.Free+" free and a "+check.Reserve+" reserve.")
	default:
		details = append(details, "The recording-storage detail state is unavailable.")
	}
	if section.MemberCount != nil {
		details = append(details, memberCountDetail(*section.MemberCount))
	}
	if len(section.MissingMembers) > 0 && section.DetailState == status.StorageDetailReady {
		details = append(details, "Missing pool members: "+strings.Join(section.MissingMembers, ", ")+".")
	} else if section.MemberCount != nil {
		details = append(details, "No pool members are missing.")
	}
	if section.State != status.SectionOK {
		if section.State == status.SectionDegraded {
			details = append([]string{"The storage check is degraded."}, details...)
		}
		if reason := strings.TrimSpace(document.Reason); reason != "" {
			details = append(details, "Status reason: "+strings.TrimSuffix(reason, ".")+".")
		}
	}
	check.Detail = strings.Join(details, " ")
	return check
}

func storageMissingMembersClause(section status.StorageSection) string {
	if len(section.MissingMembers) == 0 {
		return ""
	}
	return ": " + strings.Join(section.MissingMembers, ", ")
}

func interfaceAddress(section status.InterfaceSection) string {
	if section.Address == nil || strings.TrimSpace(*section.Address) == "" {
		return "Unavailable"
	}
	return *section.Address
}

func interfaceCarrier(section status.InterfaceSection) bool {
	return section.Carrier != nil && *section.Carrier
}

func interfaceDetail(role string, section status.InterfaceSection) string {
	var detail string
	switch {
	case section.Address == nil && section.Carrier == nil:
		detail = role + " is unavailable"
	case section.Address == nil:
		detail = role + " has no IPv4 address"
	default:
		detail = role + " has " + *section.Address
	}
	if section.Address != nil || section.Carrier != nil {
		detail += " (" + carrierDetail(section.Carrier) + ")"
	}
	if section.LastError != "" {
		detail += ": " + strings.TrimSuffix(section.LastError, ".")
	}
	return detail + "."
}

func carrierDetail(carrier *bool) string {
	switch {
	case carrier == nil:
		return "carrier unknown"
	case *carrier:
		return "carrier up"
	default:
		return "carrier down"
	}
}

func storagePath(value string) string {
	if strings.TrimSpace(value) == "" {
		return "Unavailable"
	}
	return value
}

func storageAmount(value *uint64, fallback string) string {
	if value == nil {
		return fallback
	}
	return humanBytes(*value)
}

func memberCountDetail(count int) string {
	if count == 1 {
		return "The pool reports 1 member."
	}
	return fmt.Sprintf("The pool reports %d members.", count)
}

func unavailableDetail(section string, state status.SectionState, reason string) string {
	detail := "The " + section + " status is unavailable"
	if state != "" {
		detail += " (" + string(state) + ")"
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		detail += ": " + strings.TrimSuffix(reason, ".")
	}
	return detail + "."
}
