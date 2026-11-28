package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bittern.invalid/agent/internal/launcher"
)

// fixedHelperUnitPath is the kit's fixed unit, read from the packaging tree.
var fixedHelperUnitPath = filepath.Join("..", "..", "packaging", "bittern-update.service")

func readFixedHelperUnit(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(fixedHelperUnitPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// serviceProperties parses the [Service] keys of a unit file. The file has no
// line continuations and no duplicate keys, so a map is exact.
func serviceProperties(text string) map[string]string {
	properties := map[string]string{}
	section := ""
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		if section != "service" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		properties[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	return properties
}

// transientProperties parses the --property arguments into the same map shape.
func transientProperties(t *testing.T) map[string]string {
	t.Helper()
	properties := map[string]string{}
	for _, argument := range transientHelperProperties {
		if !strings.HasPrefix(argument, "--property=") {
			t.Fatalf("transient property %q is not a --property argument", argument)
		}
		key, value, ok := strings.Cut(strings.TrimPrefix(argument, "--property="), "=")
		if !ok || key == "" {
			t.Fatalf("transient property %q has no key", argument)
		}
		properties[key] = value
	}
	return properties
}

// mirrorDrift compares the fixed unit's [Service] set with the transient one.
// The comparison is two-way, so a hardening directive added to the unit fails
// until the transient unit follows, and a transient property the unit does not
// carry is reported as drift in the other direction. ExecStart is excluded: the
// transient unit replaces it with the resolved verified path and the fixed
// arguments, which are asserted separately.
func mirrorDrift(fixed, transient map[string]string) []string {
	var problems []string
	for key, value := range fixed {
		if key == "ExecStart" {
			continue
		}
		got, ok := transient[key]
		if !ok {
			problems = append(problems, "the transient helper does not carry "+key+"="+value)
			continue
		}
		if got != value {
			problems = append(problems, "the transient helper has "+key+"="+got+", the fixed unit has "+value)
		}
	}
	for key, value := range transient {
		if key == "ExecStart" {
			continue
		}
		want, ok := fixed[key]
		if !ok {
			problems = append(problems, "the transient helper carries "+key+"="+value+" but the fixed unit does not")
			continue
		}
		if want != value {
			problems = append(problems, "the transient helper has "+key+"="+value+", the fixed unit has "+want)
		}
	}
	return problems
}

func TestTransientHelperUnitMirrorsTheFixedUnit(t *testing.T) {
	fixed := serviceProperties(readFixedHelperUnit(t))
	transient := transientProperties(t)
	for _, problem := range mirrorDrift(fixed, transient) {
		t.Error(problem)
	}
	if fixed["ExecStart"] != "/usr/libexec/bittern/bittern-update update helper" {
		t.Fatalf("fixed ExecStart = %q, want the launcher's helper profile with the fixed arguments", fixed["ExecStart"])
	}
	args := transientHelperArgs("/var/lib/bittern/app/bundles/7/files/usr/bin/bittern")
	if len(args) < 4 {
		t.Fatalf("transient args = %v, want the properties and the fixed command", args)
	}
	tail := args[len(args)-3:]
	if tail[0] != "/var/lib/bittern/app/bundles/7/files/usr/bin/bittern" || tail[1] != "update" || tail[2] != "helper" {
		t.Fatalf("transient command = %v, want <verified helper> update helper", tail)
	}
	if !strings.Contains(strings.Join(args, " "), "--unit="+TransientHelperUnit) {
		t.Fatalf("transient args do not name %s: %v", TransientHelperUnit, args)
	}
	if !strings.Contains(strings.Join(args, " "), "--collect") || !strings.Contains(strings.Join(args, " "), "--no-block") {
		t.Fatalf("transient args are not a collected no-block start: %v", args)
	}
	joined := strings.Join(args, "\x00")
	for _, property := range transientHelperProperties {
		if !strings.Contains(joined, property) {
			t.Fatalf("the start command does not pass %q: %v", property, args)
		}
	}
}

// TestMirrorDriftTestDetectsFurtherHardening proves the mirror comparison is
// not vacuous: a new sandbox directive in the fixed unit is reported, and a
// transient property the unit lacks is reported too.
func TestMirrorDriftTestDetectsFurtherHardening(t *testing.T) {
	unit := readFixedHelperUnit(t)
	hardened := strings.Replace(unit, "ProtectSystem=strict\n", "ProtectSystem=strict\nProtectProc=invisible\n", 1)
	problems := mirrorDrift(serviceProperties(hardened), transientProperties(t))
	if len(problems) == 0 {
		t.Fatal("a fixed unit hardened with ProtectProc=invisible did not report drift")
	}
	found := false
	for _, problem := range problems {
		if strings.Contains(problem, "ProtectProc=invisible") {
			found = true
		}
	}
	if !found {
		t.Fatalf("drift problems do not name the new directive: %v", problems)
	}

	transient := transientProperties(t)
	transient["ProtectProc"] = "invisible"
	problems = mirrorDrift(serviceProperties(unit), transient)
	if len(problems) == 0 {
		t.Fatal("a transient property the fixed unit lacks did not report drift")
	}
}

func TestVerifiedHelperStartUsesTheResolvedBundleBinary(t *testing.T) {
	var ran string
	err := StartVerifiedHelper(context.Background(), HelperStartOptions{
		Resolve: func() (launcher.Choice, error) {
			return launcher.Choice{Path: "/bundle/usr/bin/bittern", Generation: 7}, nil
		},
		Run: func(_ context.Context, path string) error {
			ran = path
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ran != "/bundle/usr/bin/bittern" {
		t.Fatalf("run path = %q, want the resolved active bundle binary", ran)
	}
}

func TestVerifiedHelperStartTypedFailures(t *testing.T) {
	resolveErr := errors.New("the activation pointer holds a malformed generation")
	runErr := errors.New("systemd-run: connection refused")
	cases := []struct {
		name string
		kind string
		opts HelperStartOptions
	}{
		{
			name: "resolve",
			kind: StartResolveHelper,
			opts: HelperStartOptions{
				Resolve: func() (launcher.Choice, error) { return launcher.Choice{}, resolveErr },
				Run:     func(context.Context, string) error { t.Fatal("run was called after a resolve failure"); return nil },
			},
		},
		{
			name: "transient unit",
			kind: StartTransientUnit,
			opts: HelperStartOptions{
				Resolve: func() (launcher.Choice, error) {
					return launcher.Choice{Path: "/bundle/usr/bin/bittern"}, nil
				},
				Run: func(context.Context, string) error { return runErr },
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			err := StartVerifiedHelper(context.Background(), testCase.opts)
			var startErr *StartError
			if !errors.As(err, &startErr) || startErr.Kind != testCase.kind {
				t.Fatalf("error = %v, want the typed kind %s", err, testCase.kind)
			}
			if !errors.Is(err, resolveErr) && !errors.Is(err, runErr) {
				t.Fatalf("error = %v, want the cause retained", err)
			}
		})
	}
}

// TestFailedStartLeavesNoRequestBehind covers the request this attempt wrote.
// A request that predates the attempt is kept: it is the recovery input, and
// PrepareStart still clears it on a retry.
func TestFailedStartLeavesNoRequestBehind(t *testing.T) {
	t.Run("written by this attempt", func(t *testing.T) {
		env := newTestEnv(t)
		source := env.newSourceDir(t)
		handoff, err := PrepareHandoff(env.stateRoot, source, env.options.Now())
		if err != nil {
			t.Fatal(err)
		}
		if !handoff.WroteRequest {
			t.Fatal("the handoff did not write the request")
		}
		err = StartHandoff(context.Background(), env.stateRoot, handoff, failedHelperStart())
		var startErr *StartError
		if !errors.As(err, &startErr) || startErr.Kind != StartTransientUnit {
			t.Fatalf("error = %v, want the typed transient-unit failure", err)
		}
		if _, statErr := os.Stat(env.options.paths().request); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("a failed start left the request behind: %v", statErr)
		}
		if status := DetectRecovery(recoveryOptions(env.stateRoot)); status.State != RecoveryNone {
			t.Fatalf("detection = %+v, want no stuck state after a cleaned failed start", status)
		}
	})
	t.Run("engine written incoming download", func(t *testing.T) {
		env := newTestEnv(t)
		incoming := filepath.Join(env.stateRoot, "update", "incoming", incomingCandidatePrefix+"20261128")
		if err := os.MkdirAll(incoming, 0o700); err != nil {
			t.Fatal(err)
		}
		handoff, err := PrepareHandoff(env.stateRoot, incoming, env.options.Now())
		if err != nil {
			t.Fatal(err)
		}
		if err := StartHandoff(context.Background(), env.stateRoot, handoff, failedHelperStart()); err == nil {
			t.Fatal("the failed start was accepted")
		}
		if _, statErr := os.Stat(env.requestPath()); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("the request remains: %v", statErr)
		}
		if _, statErr := os.Stat(incoming); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("the incoming download remains: %v", statErr)
		}
	})
	t.Run("pending from an earlier attempt", func(t *testing.T) {
		env := newTestEnv(t)
		source := env.newSourceDir(t)
		if _, err := PrepareHandoff(env.stateRoot, source, env.options.Now()); err != nil {
			t.Fatal(err)
		}
		handoff, err := PrepareHandoff(env.stateRoot, source, env.options.Now())
		if err != nil {
			t.Fatal(err)
		}
		if handoff.WroteRequest {
			t.Fatal("the second handoff wrote a second request")
		}
		if err := StartHandoff(context.Background(), env.stateRoot, handoff, failedHelperStart()); err == nil {
			t.Fatal("the failed start was accepted")
		}
		if _, statErr := os.Stat(env.options.paths().request); statErr != nil {
			t.Fatalf("a failed retry removed the earlier request: %v", statErr)
		}
		status := DetectRecovery(recoveryOptions(env.stateRoot))
		if status.State != RecoveryRequestPending || status.Action != RecoveryActionStart {
			t.Fatalf("detection = %+v, want the pending request the recovery action resumes", status)
		}
	})
}

// failedHelperStart is a deterministic failure of the transient unit start.
func failedHelperStart() HelperStartOptions {
	return HelperStartOptions{
		Resolve: func() (launcher.Choice, error) {
			return launcher.Choice{Path: "/bundle/usr/bin/bittern", Generation: 7}, nil
		},
		Run: func(context.Context, string) error {
			return errors.New("systemd-run: Unit bittern-update-transient.service already exists")
		},
	}
}

func (e *testEnv) requestPath() string {
	return e.options.paths().request
}

// TestStartClassificationIsSharedByTheCardAndRecovery asserts one vocabulary:
// the install start and the recovery action report the same typed kind for the
// same failure, so an operator and a test read the same reason.
func TestStartClassificationIsSharedByTheCardAndRecovery(t *testing.T) {
	cases := []struct {
		name string
		kind string
		opts HelperStartOptions
	}{
		{
			name: "resolve",
			kind: StartResolveHelper,
			opts: HelperStartOptions{
				Resolve: func() (launcher.Choice, error) {
					return launcher.Choice{}, errors.New("the activation pointer is unreadable")
				},
			},
		},
		{
			name: "transient unit",
			kind: StartTransientUnit,
			opts: failedHelperStart(),
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			installEnv := newTestEnv(t)
			source := installEnv.newSourceDir(t)
			handoff, err := PrepareHandoff(installEnv.stateRoot, source, installEnv.options.Now())
			if err != nil {
				t.Fatal(err)
			}
			installErr := StartHandoff(context.Background(), installEnv.stateRoot, handoff, testCase.opts)
			var installStartErr *StartError
			if !errors.As(installErr, &installStartErr) {
				t.Fatalf("install error = %v, want a typed start failure", installErr)
			}

			recoveryEnv := newTestEnv(t)
			writeRecoveryRequest(t, recoveryEnv)
			options := recoveryOptions(recoveryEnv.stateRoot)
			options.UnitState = func() (RecoveryUnitState, error) {
				return RecoveryUnitState{Known: true, Failed: true}, nil
			}
			options.ResolveHelper = testCase.opts.Resolve
			options.RunHelper = testCase.opts.Run
			result, recoveryErr := Recover(context.Background(), options, RecoveryActionActiveBundle)
			var recoveryStartErr *StartError
			if !errors.As(recoveryErr, &recoveryStartErr) {
				t.Fatalf("recovery error = %v, want a typed start failure", recoveryErr)
			}
			if installStartErr.Kind != testCase.kind || recoveryStartErr.Kind != testCase.kind {
				t.Fatalf("kinds = install %q, recovery %q, want %q", installStartErr.Kind, recoveryStartErr.Kind, testCase.kind)
			}
			if result.Reason != testCase.kind {
				t.Fatalf("recovery reason = %q, want the shared kind %q", result.Reason, testCase.kind)
			}
		})
	}
}

// TestPreChangeBundleStillUpdatesThroughTheFixedUnit records the compatibility
// contract: an agent that predates the transient start writes the request and
// starts bittern-update.service. The kit must keep installing it, the unit must
// still run the active bundle's helper, recovery must still be able to start
// it, and the helper must still commit the prepared request.
func TestPreChangeBundleStillUpdatesThroughTheFixedUnit(t *testing.T) {
	unit := readFixedHelperUnit(t)
	if !strings.Contains(unit, "ExecStart=/usr/libexec/bittern/bittern-update update helper") {
		t.Fatalf("the fixed unit no longer starts the launcher's helper profile:\n%s", unit)
	}
	install, err := os.ReadFile(filepath.Join("..", "..", "..", "packaging", "install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"/etc/systemd/system/bittern-update.service",
		"enable_unit bittern-update.service",
	} {
		if !strings.Contains(string(install), required) {
			t.Fatalf("the preparation kit no longer installs the fixed unit: %q is missing", required)
		}
	}
	options := RecoveryOptions{}.normalized()
	if options.Unit != DefaultUpdateUnit {
		t.Fatalf("the recovery fallback unit = %q, want %q", options.Unit, DefaultUpdateUnit)
	}

	env := newTestEnv(t)
	source := env.writeValidBundle(t, 1)
	if _, err := PrepareHandoff(env.stateRoot, source, env.options.Now()); err != nil {
		t.Fatal(err)
	}
	result, err := RunHelper(helperOptionsFromEnv(env))
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != ResultCommitted {
		t.Fatalf("result = %+v, want a committed update through the fixed unit's helper", result)
	}
	if _, err := os.Stat(env.options.paths().request); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the committed request remains: %v", err)
	}
}

// TestRecoveryStartStillUsesTheFixedUnit keeps the compatibility fallback wired.
// "Start the update again" and "resume" start bittern-update.service, which the
// kit still installs and which runs the active bundle's helper.
func TestRecoveryStartStillUsesTheFixedUnit(t *testing.T) {
	env := newTestEnv(t)
	writeRecoveryRequest(t, env)
	options := recoveryOptions(env.stateRoot)
	options.Unit = DefaultUpdateUnit
	started := 0
	options.StartUnit = func() error {
		started++
		return nil
	}
	ranHelper := false
	options.RunHelper = func(context.Context, string) error {
		ranHelper = true
		return nil
	}
	result, err := Recover(context.Background(), options, RecoveryActionStart)
	if err != nil {
		t.Fatal(err)
	}
	if started != 1 {
		t.Fatalf("fixed unit starts = %d, want 1", started)
	}
	if ranHelper {
		t.Fatal("recovery started the transient helper for a request-pending state")
	}
	if result.Status != RecoveryStarted {
		t.Fatalf("result = %+v, want started", result)
	}
}
