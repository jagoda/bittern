package kioskterminal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSwitchToAdminTerminalRefusesNonRoot(t *testing.T) {
	opened := false
	err := switchToAdminTerminal(vtDeps{
		euid: func() int { return 1000 },
		open: func(string, int, os.FileMode) (*os.File, error) {
			opened = true
			return nil, errors.New("unexpected open")
		},
		ioctl: func(uintptr, uintptr, uintptr) error {
			t.Fatal("ioctl ran as non-root")
			return nil
		},
	})
	if err == nil || !strings.Contains(err.Error(), "must run as root") {
		t.Fatalf("non-root error = %v", err)
	}
	if opened {
		t.Fatal("non-root request opened /dev/tty0")
	}
}

func TestSwitchToAdminTerminalActivatesFixedTTY2(t *testing.T) {
	device, err := os.CreateTemp(t.TempDir(), "tty0")
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	wantFD := device.Fd()

	var gotPath string
	var gotFlags int
	var gotPerm os.FileMode
	var gotFD uintptr
	var gotRequest uintptr
	var gotArg uintptr
	err = switchToAdminTerminal(vtDeps{
		euid: func() int { return 0 },
		open: func(path string, flags int, perm os.FileMode) (*os.File, error) {
			gotPath = path
			gotFlags = flags
			gotPerm = perm
			return device, nil
		},
		ioctl: func(fd, request, arg uintptr) error {
			gotFD = fd
			gotRequest = request
			gotArg = arg
			return nil
		},
	})
	if err != nil {
		t.Fatalf("switch failed: %v", err)
	}
	if gotPath != "/dev/tty0" {
		t.Fatalf("open path = %q, want /dev/tty0", gotPath)
	}
	if gotFlags != os.O_RDWR|syscall.O_NOCTTY {
		t.Fatalf("open flags = %d, want O_RDWR|O_NOCTTY", gotFlags)
	}
	if gotPerm != 0 {
		t.Fatalf("open perm = %d, want 0", gotPerm)
	}
	if gotFD != wantFD {
		t.Fatalf("ioctl fd = %d, want %d", gotFD, wantFD)
	}
	if gotRequest != 0x5606 {
		t.Fatalf("ioctl request = %#x, want VT_ACTIVATE 0x5606", gotRequest)
	}
	if gotArg != 2 {
		t.Fatalf("ioctl arg = %d, want fixed VT 2", gotArg)
	}
}

func TestSwitchToAdminTerminalPropagatesOpenAndIOCTLErrors(t *testing.T) {
	openErr := errors.New("no tty0")
	err := switchToAdminTerminal(vtDeps{
		euid: func() int { return 0 },
		open: func(string, int, os.FileMode) (*os.File, error) {
			return nil, openErr
		},
		ioctl: func(uintptr, uintptr, uintptr) error {
			t.Fatal("ioctl ran after open failure")
			return nil
		},
	})
	if !errors.Is(err, openErr) || !strings.Contains(err.Error(), "/dev/tty0") {
		t.Fatalf("open error = %v", err)
	}

	device, createErr := os.CreateTemp(t.TempDir(), "tty0")
	if createErr != nil {
		t.Fatal(createErr)
	}
	defer device.Close()
	ioctlErr := errors.New("VT_ACTIVATE denied")
	err = switchToAdminTerminal(vtDeps{
		euid: func() int { return 0 },
		open: func(string, int, os.FileMode) (*os.File, error) {
			return device, nil
		},
		ioctl: func(uintptr, uintptr, uintptr) error {
			return ioctlErr
		},
	})
	if !errors.Is(err, ioctlErr) || !strings.Contains(err.Error(), "tty2") {
		t.Fatalf("ioctl error = %v", err)
	}
}

func TestRequestSwitchStartsFixedUnitWithNoParameters(t *testing.T) {
	var gotName string
	var gotArgs []string
	var gotDeadline time.Time
	var hasDeadline bool
	err := requestSwitch(context.Background(), switchDeps{
		run: func(ctx context.Context, name string, args ...string) error {
			gotName = name
			gotArgs = append([]string(nil), args...)
			gotDeadline, hasDeadline = ctx.Deadline()
			return nil
		},
	})
	if err != nil {
		t.Fatalf("request switch: %v", err)
	}
	if gotName != "/usr/bin/systemctl" {
		t.Fatalf("systemctl path = %q", gotName)
	}
	wantArgs := []string{"start", "bittern-kiosk-tty2.service"}
	if !reflect.DeepEqual(gotArgs, wantArgs) {
		t.Fatalf("systemctl args = %#v, want %#v", gotArgs, wantArgs)
	}
	if !hasDeadline {
		t.Fatal("systemctl request has no bounded timeout")
	}
	remaining := time.Until(gotDeadline)
	if remaining <= 0 || remaining > SwitchTimeout+time.Second {
		t.Fatalf("systemctl deadline remaining = %v, want within %v", remaining, SwitchTimeout)
	}
}

func TestRequestSwitchPropagatesFailure(t *testing.T) {
	want := errors.New("unit failed")
	err := requestSwitch(context.Background(), switchDeps{
		run: func(context.Context, string, ...string) error { return want },
	})
	if !errors.Is(err, want) || !strings.Contains(err.Error(), "bittern-kiosk-tty2.service") {
		t.Fatalf("request switch error = %v", err)
	}
	if err := requestSwitch(context.Background(), switchDeps{}); err == nil {
		t.Fatal("request switch without a runner succeeded")
	}
}

func TestRequestSwitchDoesNotReadCallerControlledUnit(t *testing.T) {
	// A hostile request cannot alter the fixed path or unit; exercise the
	// production argument construction with a cancelled context and verify
	// the command still names only the fixed systemctl path and unit.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var gotName string
	var gotArgs []string
	_ = requestSwitch(ctx, switchDeps{
		run: func(_ context.Context, name string, args ...string) error {
			gotName = name
			gotArgs = append([]string(nil), args...)
			return filepath.ErrBadPattern
		},
	})
	if gotName != SystemctlPath {
		t.Fatalf("systemctl path = %q", gotName)
	}
	if !reflect.DeepEqual(gotArgs, []string{"start", UnitName}) {
		t.Fatalf("systemctl args = %#v", gotArgs)
	}
}
