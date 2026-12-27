// Package kioskterminal provides the two fixed operations behind the kiosk
// Admin terminal escape hatch:
//
//   - SwitchToAdminTerminal activates VT 2 on /dev/tty0 with VT_ACTIVATE. It
//     runs as root from the fixed on-demand bittern-kiosk-tty2.service unit,
//     outside bitternd's PrivateDevices namespace, and takes no arguments.
//   - RequestSwitch asks systemd to start that fixed oneshot unit. The kiosk
//     UI endpoint passes no parameters, so the browser cannot choose a VT,
//     command, or argument.
package kioskterminal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	// AdminVT is the fixed tty2 virtual terminal with the authenticated
	// bittern-console-login.service prompt.
	AdminVT = 2
	// DevicePath is the kernel virtual-terminal control device.
	DevicePath = "/dev/tty0"
	// UnitName is the fixed on-demand root oneshot unit installed by the kit.
	UnitName = "bittern-kiosk-tty2.service"
	// vtActivate is Linux's VT_ACTIVATE ioctl request (linux/vt.h).
	vtActivate = 0x5606
	// SystemctlPath is the fixed systemd client used to request the unit.
	SystemctlPath = "/usr/bin/systemctl"
	// SwitchTimeout bounds the systemctl request so a hung transaction fails
	// with a visible UI error instead of hanging the kiosk page.
	SwitchTimeout = 5 * time.Second
)

type vtDeps struct {
	euid  func() int
	open  func(string, int, os.FileMode) (*os.File, error)
	ioctl func(uintptr, uintptr, uintptr) error
}

func defaultVTDeps() vtDeps {
	return vtDeps{
		euid:  os.Geteuid,
		open:  os.OpenFile,
		ioctl: syscallIOCTL,
	}
}

// SwitchToAdminTerminal opens /dev/tty0 as root and asks the kernel to
// activate the fixed admin terminal VT. It refuses non-root callers and has
// no parameters that could select another VT.
func SwitchToAdminTerminal() error {
	return switchToAdminTerminal(defaultVTDeps())
}

func switchToAdminTerminal(deps vtDeps) error {
	if deps.euid == nil {
		deps.euid = os.Geteuid
	}
	if deps.open == nil {
		deps.open = os.OpenFile
	}
	if deps.ioctl == nil {
		deps.ioctl = syscallIOCTL
	}
	if deps.euid() != 0 {
		return errors.New("kiosk-terminal must run as root")
	}
	file, err := deps.open(DevicePath, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return fmt.Errorf("open %s: %w", DevicePath, err)
	}
	defer file.Close()
	if err := deps.ioctl(file.Fd(), vtActivate, uintptr(AdminVT)); err != nil {
		return fmt.Errorf("activate tty%d: %w", AdminVT, err)
	}
	return nil
}

func syscallIOCTL(fd, request, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, request, arg)
	if errno != 0 {
		return errno
	}
	return nil
}

type switchDeps struct {
	run func(context.Context, string, ...string) error
}

func defaultSwitchDeps() switchDeps {
	return switchDeps{run: runSystemctl}
}

// RequestSwitch starts the fixed on-demand systemd unit that switches the
// local display to tty2. It never takes a unit name, command, or VT from the
// caller.
func RequestSwitch(ctx context.Context) error {
	return requestSwitch(ctx, defaultSwitchDeps())
}

func requestSwitch(ctx context.Context, deps switchDeps) error {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, SwitchTimeout)
	defer cancel()
	if deps.run == nil {
		return errors.New("kiosk terminal switch is not configured")
	}
	if err := deps.run(ctx, SystemctlPath, "start", UnitName); err != nil {
		return fmt.Errorf("start %s: %w", UnitName, err)
	}
	return nil
}

func runSystemctl(ctx context.Context, name string, args ...string) error {
	command := exec.CommandContext(ctx, name, args...)
	output, err := command.CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(output))
		if text != "" {
			return fmt.Errorf("%w: %s", err, text)
		}
		return err
	}
	return nil
}
