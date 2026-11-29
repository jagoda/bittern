package apply

import (
	"strings"
	"testing"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/redact"
	"bittern.invalid/agent/internal/render"
)

func TestApplyGuardNamesTheFileAndKeyWithoutTheValue(t *testing.T) {
	const secret = "super-secret-value"
	system := newFakeSystem()
	options := testOptions(t, system)
	options.Secrets = []string{secret}
	options.Render = func(*config.Config) ([]render.File, error) {
		return []render.File{{
			Path: "frigate/config.yml",
			Data: []byte("auth:\n  reset_admin_password: false\ncameras:\n  driveway:\n    ffmpeg:\n      inputs:\n        - path: rtsp://viewer:" + secret + "@10.77.0.20:554/stream1\n"),
		}}, nil
	}
	_, err := Apply(testConfig(t, "10.77.0.1/24"), options)
	if err == nil {
		t.Fatal("a secret-bearing Frigate config was accepted")
	}
	message := err.Error()
	for _, want := range []string{
		"frigate/config.yml",
		"cameras.driveway.ffmpeg.inputs[0].path",
		"renderer",
		"placeholder",
		render.FrigateCameraEnvPath,
	} {
		if !strings.Contains(message, want) {
			t.Errorf("guard message lacks %q: %s", want, message)
		}
	}
	if strings.Contains(message, secret) {
		t.Fatalf("guard message leaked the value: %s", message)
	}
	if len(system.files) != 0 {
		t.Fatalf("a rejected render wrote live files: %v", system.files)
	}
}

func TestGeneratedSecretLocationIgnoresKeyNames(t *testing.T) {
	data := []byte("auth:\n  enabled: true\n  reset_admin_password: false\ncameras:\n  driveway:\n    name: Driveway\n")
	if location, found := generatedSecretLocation("frigate/config.yml", data, redact.New("admin")); found {
		t.Fatalf("a product key matched a camera username at %s", location)
	}
}

func TestGeneratedSecretLocationFindsAValueAndNamesItsPath(t *testing.T) {
	data := []byte("cameras:\n  driveway:\n    name: admin\n    enabled: true\n")
	location, found := generatedSecretLocation("frigate/config.yml", data, redact.New("admin"))
	if !found {
		t.Fatal("a credential value in a generated YAML value was not found")
	}
	if location != "cameras.driveway.name" {
		t.Fatalf("location = %q, want cameras.driveway.name", location)
	}
}

func TestGeneratedSecretLocationFindsATextValueAndNamesItsKey(t *testing.T) {
	data := []byte("# generated\npassword=super-secret-value\n")
	location, found := generatedSecretLocation("networkd/10-lan0.network", data, redact.New("super-secret-value"))
	if !found {
		t.Fatal("a credential value in a generated text file was not found")
	}
	if !strings.Contains(location, "line 2") || !strings.Contains(location, "password") {
		t.Fatalf("location = %q, want line 2 and password", location)
	}
}

func TestApplyGuardRedactsASecretInTheReportedKeyPath(t *testing.T) {
	system := newFakeSystem()
	options := testOptions(t, system)
	options.Secrets = []string{"admin", "hunter2"}
	options.Render = func(*config.Config) ([]render.File, error) {
		return []render.File{{
			Path: "frigate/config.yml",
			Data: []byte("credentials:\n  admin:\n    password: hunter2\n"),
		}}, nil
	}
	_, err := Apply(testConfig(t, "10.77.0.1/24"), options)
	if err == nil {
		t.Fatal("a secret-bearing value was accepted")
	}
	message := err.Error()
	if strings.Contains(message, "admin") || strings.Contains(message, "hunter2") {
		t.Fatalf("guard message leaked a credential: %s", message)
	}
	if !strings.Contains(message, "credentials.[REDACTED].password") {
		t.Fatalf("guard message did not name the redacted path: %s", message)
	}
}
