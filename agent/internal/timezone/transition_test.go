package timezone

import (
	"testing"
	"time"
)

func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	location, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("LoadLocation(%q): %v", name, err)
	}
	return location
}

func TestNextTransitionEuropeanSpringAndFall(t *testing.T) {
	berlin := mustLoad(t, "Europe/Berlin")
	spring, ok := NextTransition(berlin, time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	if !ok {
		t.Fatal("no spring transition")
	}
	if got := spring.UTC(); !got.Equal(time.Date(2027, 3, 28, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("spring = %s", got)
	}
	fall, ok := NextTransition(berlin, spring)
	if !ok {
		t.Fatal("no fall transition")
	}
	if got := fall.UTC(); !got.Equal(time.Date(2027, 10, 31, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("fall = %s", got)
	}
}

func TestNextTransitionSouthernAndHalfHour(t *testing.T) {
	sydney := mustLoad(t, "Australia/Sydney")
	spring, ok := NextTransition(sydney, time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	if !ok {
		t.Fatal("no Sydney transition")
	}
	if got := spring.UTC(); !got.Equal(time.Date(2027, 4, 3, 16, 0, 0, 0, time.UTC)) {
		t.Fatalf("Sydney fall = %s", got)
	}
	lordHowe := mustLoad(t, "Australia/Lord_Howe")
	transition, ok := NextTransition(lordHowe, time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	if !ok {
		t.Fatal("no Lord Howe transition")
	}
	if got := transition.UTC(); !got.Equal(time.Date(2027, 4, 3, 15, 0, 0, 0, time.UTC)) {
		t.Fatalf("Lord Howe fall = %s", got)
	}
}

func TestNextTransitionNoDaylightSaving(t *testing.T) {
	kolkata := mustLoad(t, "Asia/Kolkata")
	if _, ok := NextTransition(kolkata, time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)); ok {
		t.Fatal("Kolkata reported a transition")
	}
}

func TestPOSIXRuleBerlin(t *testing.T) {
	got, ok := POSIXRule(mustLoad(t, "Europe/Berlin"), time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	if !ok {
		t.Fatal("no Berlin rule")
	}
	if want := "CET-1CEST,M3.5.0,M10.5.0/3"; got != want {
		t.Fatalf("Berlin rule = %q, want %q", got, want)
	}
}

func TestPOSIXRuleNewYork(t *testing.T) {
	got, ok := POSIXRule(mustLoad(t, "America/New_York"), time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	if !ok {
		t.Fatal("no New York rule")
	}
	if want := "EST5EDT,M3.2.0,M11.1.0"; got != want {
		t.Fatalf("New York rule = %q, want %q", got, want)
	}
}

func TestPOSIXRuleSydney(t *testing.T) {
	got, ok := POSIXRule(mustLoad(t, "Australia/Sydney"), time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	if !ok {
		t.Fatal("no Sydney rule")
	}
	if want := "AEST-10AEDT,M10.1.0,M4.1.0/3"; got != want {
		t.Fatalf("Sydney rule = %q, want %q", got, want)
	}
}

func TestPOSIXRuleLordHoweCarriesThirtyMinutes(t *testing.T) {
	got, ok := POSIXRule(mustLoad(t, "Australia/Lord_Howe"), time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	if !ok {
		t.Fatal("no Lord Howe rule")
	}
	if want := "<+1030>-10:30<+11>-11,M10.1.0,M4.1.0"; got != want {
		t.Fatalf("Lord Howe rule = %q, want %q", got, want)
	}
}

func TestPOSIXRuleNoDaylightSaving(t *testing.T) {
	if rule, ok := POSIXRule(mustLoad(t, "Asia/Kolkata"), time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)); ok {
		t.Fatalf("Kolkata rule = %q, want none", rule)
	}
}
