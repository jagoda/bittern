package main

import (
	"fmt"

	"bittern.invalid/agent/internal/kioskterminal"
)

// switchAdminTerminal is replaceable in tests; production always activates the
// fixed tty2 virtual terminal and accepts no caller-selected VT.
var switchAdminTerminal = kioskterminal.SwitchToAdminTerminal

// runKioskTerminal implements the fixed root helper invoked by
// bittern-kiosk-tty2.service. It takes no arguments so the browser cannot
// select a VT or command.
func runKioskTerminal(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("unexpected arguments: %v", args)
	}
	return switchAdminTerminal()
}
