package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/auth"
	secretstore "bittern.invalid/agent/internal/secrets"
)

const consoleTestPassword = "correct horse battery staple"

func writeConsoleTestAuthState(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	secretsPath := filepath.Join(base, "secrets.yaml")
	statePath := filepath.Join(base, "auth.json")
	if err := secretstore.Save(secretsPath, secretstore.Document{
		SchemaVersion: 1,
		Identity:      secretstore.Identity{ID: "console-test"},
		SetupToken:    "console-test-setup-token",
		TLS:           secretstore.TLS{PrivateKeyPEM: "test"},
	}); err != nil {
		t.Fatal(err)
	}
	store, err := auth.Open(auth.Options{
		SecretsPath: secretsPath,
		StatePath:   statePath,
		Iterations:  1000,
		Now:         func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CompleteSetup("console-test-setup-token", consoleTestPassword, "127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatal(err)
	}
	return statePath
}

func TestConsoleLoginSuccessStartsShell(t *testing.T) {
	statePath := writeConsoleTestAuthState(t)
	var output bytes.Buffer
	shellCalled := 0
	deps := consoleLoginDeps{
		euid: func() int { return 0 },
		readPassword: func(prompt string, out io.Writer) (string, error) {
			if !strings.Contains(prompt, "password") {
				t.Fatalf("prompt = %q", prompt)
			}
			return consoleTestPassword, nil
		},
		sleep: func(time.Duration) { t.Fatal("successful login slept") },
		shell: func() error {
			shellCalled++
			return nil
		},
		out: &output,
	}
	if err := runConsoleLoginWith([]string{"--auth-state", statePath}, deps); err != nil {
		t.Fatalf("console login failed: %v", err)
	}
	if shellCalled != 1 {
		t.Fatalf("shell calls = %d, want 1", shellCalled)
	}
	if strings.Contains(output.String(), consoleTestPassword) {
		t.Fatal("console login output contained the password")
	}
	if !strings.Contains(output.String(), "Ctrl+Alt+F1") || !strings.Contains(output.String(), "chvt 1") {
		t.Fatalf("console login output has no return-to-kiosk hint: %q", output.String())
	}
}

func TestConsoleLoginWrongPasswordRetriesWithBackoffThenLocks(t *testing.T) {
	statePath := writeConsoleTestAuthState(t)
	var output bytes.Buffer
	prompts := 0
	shellCalled := false
	var sleeps []time.Duration
	deps := consoleLoginDeps{
		euid: func() int { return 0 },
		readPassword: func(string, io.Writer) (string, error) {
			prompts++
			return "wrong password", nil
		},
		sleep: func(delay time.Duration) { sleeps = append(sleeps, delay) },
		shell: func() error {
			shellCalled = true
			return nil
		},
		out: &output,
	}
	err := runConsoleLoginWith([]string{"--auth-state", statePath, "--attempts", "3"}, deps)
	if err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("error = %v, want lockout", err)
	}
	if prompts != 3 {
		t.Fatalf("prompts = %d, want 3", prompts)
	}
	if shellCalled {
		t.Fatal("wrong password started a shell")
	}
	if len(sleeps) != 2 || sleeps[0] != time.Second || sleeps[1] != 2*time.Second {
		t.Fatalf("backoff sleeps = %v, want [1s 2s]", sleeps)
	}
	if strings.Contains(output.String(), "wrong password") {
		t.Fatal("console login output contained the attempted password")
	}
	if strings.Contains(output.String(), consoleTestPassword) {
		t.Fatal("console login output contained the stored password")
	}
}

func TestConsoleLoginWrongThenCorrectStartsShell(t *testing.T) {
	statePath := writeConsoleTestAuthState(t)
	attempts := 0
	shellCalled := 0
	slept := 0
	err := runConsoleLoginWith([]string{"--auth-state", statePath}, consoleLoginDeps{
		euid: func() int { return 0 },
		readPassword: func(string, io.Writer) (string, error) {
			attempts++
			if attempts == 1 {
				return "wrong", nil
			}
			return consoleTestPassword, nil
		},
		sleep: func(time.Duration) { slept++ },
		shell: func() error {
			shellCalled++
			return nil
		},
		out: &bytes.Buffer{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if attempts != 2 || slept != 1 || shellCalled != 1 {
		t.Fatalf("attempts=%d slept=%d shell=%d", attempts, slept, shellCalled)
	}
}

func TestConsoleLoginRejectsUnconfiguredAndNonRoot(t *testing.T) {
	base := t.TempDir()
	statePath := filepath.Join(base, "auth.json")
	prompted := false
	shellCalled := false
	deps := consoleLoginDeps{
		euid: func() int { return 0 },
		readPassword: func(string, io.Writer) (string, error) {
			prompted = true
			return consoleTestPassword, nil
		},
		sleep: func(time.Duration) {},
		shell: func() error {
			shellCalled = true
			return nil
		},
		out: &bytes.Buffer{},
	}
	err := runConsoleLoginWith([]string{"--auth-state", statePath}, deps)
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("unconfigured error = %v", err)
	}
	if prompted || shellCalled {
		t.Fatal("unconfigured login prompted or started a shell")
	}

	// A state file with no password is also unconfigured (setup incomplete).
	incomplete := filepath.Join(base, "incomplete-auth.json")
	if err := os.WriteFile(incomplete, []byte(`{"schema_version":1}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = runConsoleLoginWith([]string{"--auth-state", incomplete}, deps)
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("incomplete error = %v", err)
	}

	// A corrupted/locked state is refused before prompting.
	locked := filepath.Join(base, "locked-auth.json")
	if err := os.WriteFile(locked, []byte(`{"schema_version":99}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = runConsoleLoginWith([]string{"--auth-state", locked}, deps)
	if err == nil || !strings.Contains(err.Error(), "authentication state") {
		t.Fatalf("locked state error = %v", err)
	}

	configured := writeConsoleTestAuthState(t)
	nonRootDeps := deps
	nonRootDeps.euid = func() int { return 1000 }
	err = runConsoleLoginWith([]string{"--auth-state", configured}, nonRootDeps)
	if err == nil || !strings.Contains(err.Error(), "must run as root") {
		t.Fatalf("non-root error = %v", err)
	}
	if prompted || shellCalled {
		t.Fatal("non-root invocation prompted or started a shell")
	}
}

func TestConsoleLoginNeedsTerminalAndNeverPromptsWithoutIt(t *testing.T) {
	if _, err := readPasswordFromTTY("password: ", &bytes.Buffer{}); err == nil {
		t.Fatal("readPasswordFromTTY accepted a non-terminal input")
	}
}

func TestConsoleLoginRejectsBadAttemptsFlag(t *testing.T) {
	if err := runConsoleLoginWith([]string{"--attempts", "0"}, consoleLoginDeps{
		euid: func() int { return 0 },
		out:  &bytes.Buffer{},
	}); err == nil {
		t.Fatal("attempts=0 was accepted")
	}
}
