package update

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"bittern.invalid/agent/internal/launcher"
)

// TransientHelperUnit is the fixed name of the transient unit that runs the
// active verified bundle's helper. One fixed name lets recovery detection see a
// live transaction that outlived a bitternd restart, and refuses a second
// concurrent start while one is loaded. --collect unloads it when it exits, so
// the fixed helper unit's state stays the durable observation for an old agent.
const TransientHelperUnit = "bittern-update-transient.service"

// Helper start kinds. They are the typed classification for a start that never
// reached the transaction. The install card, the CLI, and the recovery action
// all report the same kind for the same failure; none of them classifies by
// matching error text.
const (
	StartResolveHelper = "start.helper-resolve"
	StartTransientUnit = "start.transient-unit"
)

// HelperStartOptions carries the seams of the shared start path. A nil seam
// uses the production launcher and systemd-run.
type HelperStartOptions struct {
	Resolve func() (launcher.Choice, error)
	Run     func(ctx context.Context, path string) error
}

func (o HelperStartOptions) normalized() HelperStartOptions {
	if o.Resolve == nil {
		o.Resolve = func() (launcher.Choice, error) {
			return launcher.Resolve(launcher.HelperConfig())
		}
	}
	if o.Run == nil {
		o.Run = startTransientHelper
	}
	return o
}

// StartVerifiedHelper resolves the active verified bundle's bittern binary and
// starts it in the transient helper unit with the fixed "update helper"
// arguments. The install card, the CLI, and the recovery action call this one
// function, so the sandbox, the resolved binary, and the failure classification
// cannot diverge between them.
//
// The binary is the one launcher.Resolve selects for the helper profile: the
// file the activation pointer names inside a verified bundle generation, or the
// installed baseline when no bundle is active. The launcher accepts only a
// regular, executable, root-owned file and never follows a symlink. A bundle
// generation is promoted only after its manifest and payload digests verify
// against the pinned key, so this adds no trust input beyond the pointer the
// transaction already writes.
func StartVerifiedHelper(ctx context.Context, options HelperStartOptions) error {
	options = options.normalized()
	choice, err := options.Resolve()
	if err != nil {
		return NewStartError(StartResolveHelper, err, "resolve the active verified update helper: %v", err)
	}
	if err := options.Run(ctx, choice.Path); err != nil {
		return NewStartError(StartTransientUnit, err, "start %s with %s: %v", TransientHelperUnit, choice.Path, err)
	}
	return nil
}

// StartHandoff starts a prepared request through the shared start path. A start
// that fails removes the request this attempt wrote, so the card never leaves a
// request with no transaction behind it. A request that predates this attempt
// is kept: it is the input the recovery actions classify and resume. The local
// download is removed only when it is an engine-written incoming source.
func StartHandoff(ctx context.Context, stateRoot string, handoff Handoff, options HelperStartOptions) error {
	if err := StartVerifiedHelper(ctx, options); err != nil {
		if handoff.WroteRequest {
			_ = RemoveRequest(RequestPath(stateRoot))
		}
		if handoff.Request.Source == RequestSourceLocalFile {
			_ = RemoveIncomingSource(stateRoot, handoff.Request.SourcePath)
		}
		return err
	}
	return nil
}

// startTransientHelper starts path update helper in the transient unit. It is
// the production Run seam of StartVerifiedHelper and the default recovery
// helper start.
func startTransientHelper(ctx context.Context, path string) error {
	output, err := exec.CommandContext(ctx, "/usr/bin/systemd-run", transientHelperArgs(path)...).CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(output))
		if detail == "" {
			return fmt.Errorf("systemd-run: %v", err)
		}
		return fmt.Errorf("systemd-run: %v: %s", err, detail)
	}
	return nil
}

// transientHelperArgs builds the fixed systemd-run command. The unit name,
// collection, and sandbox properties are fixed; the only variable is the
// resolved helper path, which the launcher selected and verified.
func transientHelperArgs(path string) []string {
	args := []string{
		"--unit=" + TransientHelperUnit,
		"--collect",
		"--no-block",
		"--quiet",
	}
	args = append(args, transientHelperProperties...)
	return append(args, path, "update", "helper")
}

// transientHelperProperties is the transient helper's complete [Service]
// property set. It mirrors packaging/bittern-update.service with ExecStart
// replaced by the active bundle's verified binary and the fixed "update helper"
// arguments. TestTransientHelperUnitMirrorsTheFixedUnit compares this list with
// the unit file in both directions, so a new hardening directive in the unit
// fails the test until the transient unit carries it too.
var transientHelperProperties = []string{
	"--property=Type=oneshot",
	"--property=TimeoutStartSec=2h",
	"--property=Restart=no",
	"--property=User=root",
	"--property=Group=root",
	"--property=UMask=0077",
	"--property=StateDirectory=bittern",
	"--property=ReadWritePaths=/etc /var/lib/bittern",
	"--property=CapabilityBoundingSet=",
	"--property=AmbientCapabilities=",
	"--property=RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK",
	"--property=ProtectSystem=strict",
	"--property=ProtectHome=true",
	"--property=PrivateTmp=true",
	"--property=ProtectKernelTunables=true",
	"--property=ProtectKernelModules=true",
	"--property=ProtectKernelLogs=true",
	"--property=ProtectControlGroups=true",
	"--property=ProtectClock=true",
	"--property=ProtectHostname=true",
	"--property=RestrictNamespaces=true",
	"--property=RestrictRealtime=true",
	"--property=RestrictSUIDSGID=true",
	"--property=LockPersonality=true",
	"--property=MemoryDenyWriteExecute=true",
	"--property=RemoveIPC=true",
	"--property=NoNewPrivileges=true",
	"--property=SystemCallArchitectures=native",
	"--property=SystemCallFilter=@system-service",
	"--property=SystemCallErrorNumber=EPERM",
}

// startFailureReason returns the stable typed reason for a failed helper start.
// The recovery action reports the same kind the install card and the CLI use.
func startFailureReason(err error) string {
	var startErr *StartError
	if errors.As(err, &startErr) && startErr.Kind != "" {
		return startErr.Kind
	}
	return StartTransientUnit
}
