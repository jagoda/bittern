package ui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/launcher"
	"bittern.invalid/agent/internal/update"
)

func preparedHandoff(t *testing.T, stateRoot string) update.Handoff {
	t.Helper()
	source := filepath.Join(stateRoot, "source")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	handoff, err := update.PrepareHandoff(stateRoot, source, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !handoff.WroteRequest {
		t.Fatal("the handoff did not write a request")
	}
	return handoff
}

func activeBundleHelper() (launcher.Choice, error) {
	return launcher.Choice{Path: "/bundle/usr/bin/bittern", Generation: 7}, nil
}

func TestUpdateInstallStartsTheTransientHelperNotTheFixedUnit(t *testing.T) {
	stateRoot := t.TempDir()
	handoff := preparedHandoff(t, stateRoot)
	ran := ""
	service := &AgentUpdateService{
		StateRoot:     stateRoot,
		ResolveHelper: activeBundleHelper,
		RunHelper: func(_ context.Context, path string) error {
			ran = path
			return nil
		},
	}
	if err := service.startHandoff(context.Background(), handoff); err != nil {
		t.Fatal(err)
	}
	if ran != "/bundle/usr/bin/bittern" {
		t.Fatalf("helper path = %q, want the active bundle's verified binary", ran)
	}
	if _, err := os.Stat(update.RequestPath(stateRoot)); err != nil {
		t.Fatalf("the request is missing after a successful start: %v", err)
	}
}

func TestUpdateStartFailureLeavesNoRequestAndNamesTheStep(t *testing.T) {
	stateRoot := t.TempDir()
	handoff := preparedHandoff(t, stateRoot)
	service := &AgentUpdateService{
		StateRoot:     stateRoot,
		ResolveHelper: activeBundleHelper,
		RunHelper: func(context.Context, string) error {
			return errors.New("systemd-run: Unit bittern-update-transient.service already exists")
		},
	}
	err := service.startHandoff(context.Background(), handoff)
	var startErr *update.StartError
	if !errors.As(err, &startErr) || startErr.Kind != update.StartTransientUnit {
		t.Fatalf("error = %v, want the typed transient-unit failure", err)
	}
	if _, statErr := os.Stat(update.RequestPath(stateRoot)); !os.IsNotExist(statErr) {
		t.Fatalf("a failed start left the request behind: %v", statErr)
	}
	progress := startFailureProgress(err)
	if progress.FailureStep != "starting the update transaction" {
		t.Fatalf("step = %q, want the start transaction step", progress.FailureStep)
	}
	if !strings.Contains(progress.FailureDetail, update.StartTransientUnit) {
		t.Fatalf("detail = %q, want the typed reason", progress.FailureDetail)
	}
}

func TestRecoveryUsesTheSameStartSeamsAsTheCard(t *testing.T) {
	stateRoot := t.TempDir()
	_ = preparedHandoff(t, stateRoot)
	ran := ""
	service := &AgentUpdateService{
		StateRoot:     stateRoot,
		ResolveHelper: activeBundleHelper,
		RunHelper: func(_ context.Context, path string) error {
			ran = path
			// A real helper consumes the request; the recovery verifier reads
			// the cleared request as work in progress.
			return update.RemoveRequest(update.RequestPath(stateRoot))
		},
		RecoveryOptions: update.RecoveryOptions{
			UnitState: func() (update.RecoveryUnitState, error) {
				return update.RecoveryUnitState{Known: true, Failed: true}, nil
			},
			Sleep:         func(time.Duration) {},
			VerifyTimeout: 5 * time.Millisecond,
		},
	}
	result, err := service.Recover(context.Background(), update.RecoveryActionActiveBundle)
	if err != nil {
		t.Fatal(err)
	}
	if ran != "/bundle/usr/bin/bittern" {
		t.Fatalf("recovery ran %q, want the same resolved helper as the card", ran)
	}
	if result.Status != update.RecoveryStarted {
		t.Fatalf("result = %+v, want started", result)
	}
}
