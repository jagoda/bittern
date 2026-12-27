package main

import (
	"errors"
	"strings"
	"testing"
)

func TestKioskTerminalTakesNoArgumentsAndCallsFixedSwitch(t *testing.T) {
	previous := switchAdminTerminal
	t.Cleanup(func() { switchAdminTerminal = previous })
	calls := 0
	switchAdminTerminal = func() error {
		calls++
		return nil
	}
	if err := runKioskTerminal(nil); err != nil {
		t.Fatalf("runKioskTerminal: %v", err)
	}
	if calls != 1 {
		t.Fatalf("switch calls = %d, want 1", calls)
	}
	if err := runKioskTerminal([]string{"--vt", "3"}); err == nil || !strings.Contains(err.Error(), "unexpected arguments") {
		t.Fatalf("argument error = %v", err)
	}
	if calls != 1 {
		t.Fatal("arguments still invoked the VT switch")
	}
}

func TestKioskTerminalPropagatesSwitchFailure(t *testing.T) {
	previous := switchAdminTerminal
	t.Cleanup(func() { switchAdminTerminal = previous })
	want := errors.New("no /dev/tty0")
	switchAdminTerminal = func() error { return want }
	if err := runKioskTerminal(nil); !errors.Is(err, want) {
		t.Fatalf("runKioskTerminal error = %v", err)
	}
}
