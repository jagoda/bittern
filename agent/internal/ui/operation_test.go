package ui

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"bittern.invalid/agent/internal/apply"
)

type blockingOperationApplier struct {
	mu      sync.Mutex
	calls   int
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func newBlockingOperationApplier() *blockingOperationApplier {
	return &blockingOperationApplier{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (a *blockingOperationApplier) Apply(ctx context.Context, request ApplyRequest) error {
	_, err := a.ApplyWithProgress(ctx, request, nil)
	return err
}

func (a *blockingOperationApplier) ApplyWithProgress(_ context.Context, _ ApplyRequest, progress func(apply.StepProgress)) (apply.Result, error) {
	a.mu.Lock()
	a.calls++
	a.mu.Unlock()
	if progress != nil {
		progress(apply.StepProgress{
			Phase:     "apply",
			Index:     0,
			Total:     2,
			Completed: 0,
			Step: apply.Step{
				Key:  "restart:bittern-frigate.service",
				Kind: "restart",
				Unit: "bittern-frigate.service",
			},
		})
	}
	a.once.Do(func() { close(a.started) })
	<-a.release
	return apply.Result{Status: apply.StatusApplied, Generation: 2}, nil
}

func (a *blockingOperationApplier) callCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

type failingOperationApplier struct {
	failingStep string
}

func (a failingOperationApplier) Apply(ctx context.Context, request ApplyRequest) error {
	_, err := a.ApplyWithProgress(ctx, request, nil)
	return err
}

func (a failingOperationApplier) ApplyWithProgress(_ context.Context, _ ApplyRequest, progress func(apply.StepProgress)) (apply.Result, error) {
	step := apply.Step{Key: a.failingStep, Kind: "restart", Unit: "bittern-frigate.service"}
	if progress != nil {
		progress(apply.StepProgress{Phase: "apply", Index: 5, Total: 9, Completed: 5, Step: step})
	}
	return apply.Result{
		Status:             apply.StatusRolledBack,
		Generation:         4,
		PreviousGeneration: 3,
		FailingStep:        a.failingStep,
		Failure:            "health check frigate-api failed: connection refused",
	}, context.Canceled
}

func TestApplyOperationSurvivesReloadAndRefusesASecondStart(t *testing.T) {
	applier := newBlockingOperationApplier()
	stateRoot := t.TempDir()
	server, client := newTestServer(t, Options{
		Applier:   applier,
		StateRoot: stateRoot,
	})
	completeToReview(t, client, server.URL)
	disableRedirects(client)

	response, err := client.PostForm(server.URL+"/ui/wizard/apply", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("apply status = %d, want 303", response.StatusCode)
	}
	if location := response.Header.Get("Location"); location != BasePath+"/wizard/apply" {
		t.Fatalf("apply location = %q, want the operation page", location)
	}

	select {
	case <-applier.started:
	case <-time.After(2 * time.Second):
		t.Fatal("the apply operation did not start")
	}

	status, body := getPage(t, client, server.URL+"/ui/wizard/apply")
	if status != http.StatusOK {
		t.Fatalf("operation page status = %d\n%s", status, body)
	}
	assertContains(t, body,
		"Applying configuration",
		"Restarting Frigate",
		"downloading the Frigate container image",
		"0 of 2 done; 2 remaining",
		"It is safe to close this page",
	)
	record, err := readOperation(stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	if record == nil || record.State != operationStateRunning {
		t.Fatalf("operation record = %+v, want running", record)
	}
	if record.CurrentStep != "restart:bittern-frigate.service" || record.StartedAt == "" {
		t.Fatalf("operation did not record the step and start time: %+v", record)
	}
	startedAt := record.StartedAt
	data, err := os.ReadFile(operationPath(stateRoot))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "s3cret") || strings.Contains(string(data), "rtsp://") {
		t.Fatalf("operation record contains a camera secret: %s", data)
	}

	// A reload is the same operation, not a second one.
	_, body = getPage(t, client, server.URL+"/ui/wizard/apply")
	assertContains(t, body, "Restarting Frigate", "0 of 2 done")
	record, err = readOperation(stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	if record.StartedAt != startedAt {
		t.Fatalf("reload replaced the operation: started_at %q, want %q", record.StartedAt, startedAt)
	}
	if applier.callCount() != 1 {
		t.Fatalf("apply calls = %d, want 1 after a reload", applier.callCount())
	}

	response, err = client.PostForm(server.URL+"/ui/wizard/apply", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Fatalf("second apply status = %d, want 303", response.StatusCode)
	}
	if location := response.Header.Get("Location"); location != BasePath+"/wizard/apply?busy=1" {
		t.Fatalf("second apply location = %q, want the busy operation page", location)
	}
	_, body = getPage(t, client, server.URL+"/ui/wizard/apply?busy=1")
	assertContains(t, body, "An apply is already running", "did not start another apply", "Restarting Frigate")
	if applier.callCount() != 1 {
		t.Fatalf("second start ran another apply: calls = %d", applier.callCount())
	}

	close(applier.release)
	waitForTerminalOperation(t, stateRoot)
	_, result := getPage(t, client, server.URL+"/ui/wizard/result")
	assertContains(t, result,
		"Configuration applied",
		"Succeeded",
		"2 of 2 done",
	)
	if applier.callCount() != 1 {
		t.Fatalf("completed operation ran %d applies, want 1", applier.callCount())
	}
}

func TestFailedApplyResultNamesTheFailingStep(t *testing.T) {
	stateRoot := t.TempDir()
	server, client := newTestServer(t, Options{
		Applier:   failingOperationApplier{failingStep: "restart:bittern-frigate.service"},
		StateRoot: stateRoot,
	})
	completeToReview(t, client, server.URL)

	status, body := postPage(t, client, server.URL+"/ui/wizard/apply", url.Values{})
	if status != http.StatusOK {
		t.Fatalf("result status = %d\n%s", status, body)
	}
	assertContains(t, body,
		"Configuration rolled back",
		"The apply failed at this step: Restarting Frigate.",
		"Rolled back to",
		"Generation 3",
		"health check frigate-api failed",
		"What was rolled back",
		"Open status",
	)

	record, err := readOperation(stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	if record == nil || record.State != operationStateRolledBack {
		t.Fatalf("operation record = %+v, want rolled back", record)
	}
	if record.FailingStep != "restart:bittern-frigate.service" ||
		record.FailingStepLabel != "Restarting Frigate" {
		t.Fatalf("operation did not record the failing step and its label: %+v", record)
	}
	if record.Result == nil || record.Result.PreviousGeneration != 3 {
		t.Fatalf("operation result did not record the restored generation: %+v", record.Result)
	}
}

func waitForTerminalOperation(t *testing.T, stateRoot string) *Operation {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		record, err := readOperation(stateRoot)
		if err != nil {
			t.Fatal(err)
		}
		if record != nil && record.State != operationStateRunning {
			return record
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the operation did not reach a terminal state")
	return nil
}

func TestOperationStateLabelsAreSentenceCase(t *testing.T) {
	for _, testCase := range []struct {
		state string
		label string
	}{
		{operationStateRunning, "Running"},
		{operationStateSucceeded, "Succeeded"},
		{operationStateFailed, "Failed"},
		{operationStateRolledBack, "Rolled back"},
	} {
		label, class := operationStateLabel(testCase.state)
		if label != testCase.label {
			t.Errorf("label for %s = %q, want %q", testCase.state, label, testCase.label)
		}
		if class == "" {
			t.Errorf("state %s has no badge class", testCase.state)
		}
	}
}
