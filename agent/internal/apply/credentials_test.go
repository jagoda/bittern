package apply

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/redact"
)

// credentialedProfileConfig is the render fixture with one camera that has a
// main and a sub profile and a credentials_ref. It is the shape an update
// carries after ONVIF profile collection.
func credentialedProfileConfig(t *testing.T) *config.Config {
	t.Helper()
	cfg, validationErrors := config.Load(filepath.Join("..", "..", "..", "tests/render/profiles/appliance.yaml"))
	if len(validationErrors) != 0 || cfg == nil {
		t.Fatalf("fixture did not validate: %v", validationErrors)
	}
	return cfg
}

func credentialedSecrets(t *testing.T, username, password string) (string, []byte) {
	t.Helper()
	data := []byte("schema_version: 1\n" +
		"admin_password: " + password + "\n" +
		"cameras:\n" +
		"  driveway:\n" +
		"    username: " + username + "\n" +
		"    password: " + password + "\n" +
		"  side_gate:\n" +
		"    username: " + username + "\n" +
		"    password: " + password + "\n")
	path := filepath.Join(t.TempDir(), "secrets.yaml")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, data
}

func stagedOptions(t *testing.T, secretsPath string, secrets []byte) (Options, *fakeSystem) {
	t.Helper()
	system := newFakeSystem()
	return Options{
		StateRoot:   filepath.Join(t.TempDir(), "state"),
		LiveRoot:    filepath.Join(t.TempDir(), "live"),
		System:      system,
		Secrets:     redact.ValuesFromYAML(secrets),
		SecretsPath: secretsPath,
		Now:         func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
	}, system
}

// TestApplyStagedAcceptsCredentialedProfiles is the field regression. The
// update helper registers every scalar in secrets.yaml, including a camera
// username. A camera whose username is admin used to make the rendered-file
// guard read the product key auth.reset_admin_password as a credential value,
// so every update of that device rolled back with
// "generated file frigate/config.yml contains a secret value".
func TestApplyStagedAcceptsCredentialedProfiles(t *testing.T) {
	cfg := credentialedProfileConfig(t)
	secretsPath, data := credentialedSecrets(t, "admin", "2f8c1d7a4b6e9c0f")
	options, system := stagedOptions(t, secretsPath, data)

	staged, err := ApplyStaged(cfg, options)
	if err != nil {
		t.Fatalf("a credentialed camera with two profiles was refused: %v", err)
	}
	if !staged.Wrote {
		t.Fatal("the staged apply wrote no live file")
	}

	configPath := filepath.Join(options.LiveRoot, "var/lib/bittern/frigate/config.yml")
	configFile := string(system.files[configPath])
	for _, want := range []string{
		"{FRIGATE_CAMERA_DRIVEWAY_RTSP_URL}",
		"{FRIGATE_CAMERA_DRIVEWAY_SUB_RTSP_URL}",
		"auth:\n    enabled: true\n    reset_admin_password: false",
	} {
		if !strings.Contains(configFile, want) {
			t.Errorf("config.yml does not carry %q:\n%s", want, configFile)
		}
	}
	envPath := filepath.Join(options.LiveRoot, "var/lib/bittern/frigate/cameras.env")
	envFile := string(system.files[envPath])
	if !strings.Contains(envFile, "FRIGATE_CAMERA_DRIVEWAY_RTSP_URL=rtsp://admin:2f8c1d7a4b6e9c0f@10.110.0.20:554/Streaming/Channels/101?transport=tcp") ||
		!strings.Contains(envFile, "FRIGATE_CAMERA_DRIVEWAY_SUB_RTSP_URL=rtsp://admin:2f8c1d7a4b6e9c0f@10.110.0.20:554/Streaming/Channels/102") {
		t.Fatalf("the env file does not carry both profile URLs: %q", envFile)
	}
	if system.modes[envPath] != fs.FileMode(0o600) {
		t.Fatalf("env mode = %o, want 600", system.modes[envPath])
	}
}

// TestApplyStagedGeneratedFilesCarryNoStoredCredential scans every staged and
// live generated file, except the mode 0600 camera env file, for every stored
// credential value. A new field that carries a credential must be covered by
// this test.
func TestApplyStagedGeneratedFilesCarryNoStoredCredential(t *testing.T) {
	cfg := credentialedProfileConfig(t)
	secretsPath, data := credentialedSecrets(t, "camera-user-7f3a", "camera-pass-91bc")
	options, system := stagedOptions(t, secretsPath, data)
	if _, err := ApplyStaged(cfg, options); err != nil {
		t.Fatalf("staged apply failed: %v", err)
	}
	values := redact.ValuesFromYAML(data)
	redactor := redact.New(values...)
	scanned := 0
	check := func(path string, content []byte) {
		scanned++
		if location, found := generatedSecretLocation(path, content, redactor); found {
			t.Errorf("generated file %s carries a stored credential at %s", path, location)
		}
		// The literal scan is deliberate and stricter than the guard: the
		// stored value must not appear anywhere except cameras.env.
		for _, value := range values {
			if len(value) >= 8 && strings.Contains(string(content), value) {
				t.Errorf("generated file %s carries the stored value", path)
			}
		}
	}
	for path, content := range system.files {
		if filepath.Base(path) == "cameras.env" {
			continue
		}
		check(path, content)
	}
	generations, err := os.ReadDir(filepath.Join(options.StateRoot, "generations"))
	if err != nil {
		t.Fatal(err)
	}
	for _, generation := range generations {
		filesRoot := filepath.Join(options.StateRoot, "generations", generation.Name(), "files")
		err := filepath.WalkDir(filesRoot, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || filepath.Base(path) == "cameras.env" {
				return nil
			}
			content, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			check(path, content)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if scanned == 0 {
		t.Fatal("the credential scan did not inspect a generated file")
	}
}
