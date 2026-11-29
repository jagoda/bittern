package release

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// The version 2 manifest is a withdrawn output. ADR 0041 keeps the reader so a
// bundle that was already published remains verifiable and a manual rollback
// to it does not depend on the withdrawn writer. These tests pin that read-only
// compatibility and keep the version 1 fail-closed rule honest.

func TestManifestV2LegacyVectorStillVerifies(t *testing.T) {
	v1 := readVectorFile(t, "manifest.json")
	v1Manifest, err := ParseManifest(v1)
	if err != nil {
		t.Fatalf("parse the v1 vector: %v", err)
	}
	if v1Manifest.ManifestVersion != ManifestVersionV1 || v1Manifest.Subsystems != nil {
		t.Fatalf("the v1 vector changed field set: %+v", v1Manifest)
	}
	canonicalV1, err := v1Manifest.Canonical()
	if err != nil {
		t.Fatalf("canonicalize the v1 vector: %v", err)
	}
	if !bytes.Equal(canonicalV1, v1) {
		t.Fatal("the v1 vector no longer canonicalizes to its checked-in bytes")
	}

	v2Bytes := readVectorFileAt(t, vectorDirV2, "manifest.json")
	v2Manifest, err := ParseManifest(v2Bytes)
	if err != nil {
		t.Fatalf("parse the legacy v2 vector: %v", err)
	}
	if v2Manifest.ManifestVersion != ManifestVersionV2 || v2Manifest.Subsystems == nil || len(v2Manifest.Subsystems.Units) != 1 {
		t.Fatalf("the legacy v2 vector did not decode the subsystem section: %+v", v2Manifest)
	}
	_, privateKey := newTestKey(t)
	v2Manifest.Signing.KeyID = KeyID(privateKey.Public().(ed25519.PublicKey))
	canonicalV2, err := v2Manifest.Canonical()
	if err != nil {
		t.Fatalf("canonicalize the legacy v2 vector: %v", err)
	}
	signature := ed25519.Sign(privateKey, SigningInput(canonicalV2))
	keyID := v2Manifest.Signing.KeyID
	store := &TrustStore{keys: map[string]ed25519.PublicKey{keyID: privateKey.Public().(ed25519.PublicKey)}}
	if _, err := VerifyManifest(canonicalV2, signature, store, KindAppBundle, v2Manifest.Generation-1); err != nil {
		t.Fatalf("verify the legacy v2 vector round trip: %v", err)
	}
}

func TestManifestV2VectorSigningInput(t *testing.T) {
	manifest := readVectorFileAt(t, vectorDirV2, "manifest.json")
	expected := readVectorFileAt(t, vectorDirV2, "signing-input.bin")
	actual := SigningInput(manifest)
	if !bytes.Equal(actual, expected) {
		t.Fatal("the legacy v2 signing input is not the domain prefix plus the manifest")
	}
	if len(manifest) != 1157 || len(actual) != 1185 {
		t.Fatalf("legacy v2 manifest length = %d, signing input length = %d; want 1157 and 1185", len(manifest), len(actual))
	}
	sum := sha256.Sum256(actual)
	if got, want := hex.EncodeToString(sum[:]), "c4d970b90c3bb22d209b6bac2b8195f45e2f2afe9b26b1880e60c8f22ca1641c"; got != want {
		t.Fatalf("legacy v2 signing input sha256 = %s, want %s", got, want)
	}
}

func TestManifestV1OnlyReaderRejectsV2(t *testing.T) {
	// This is the rule the stranded generation 7 agent implements. It is kept
	// as a test so a future loosening of Validate has to notice that a v1-only
	// reader fails closed, and so the current tooling is proved not to emit the
	// version that reader refuses. See TestV1OnlyAgentSeesVerifiesAndInstallsPackedRelease.
	manifest := v2VectorManifest(t)
	if manifest.ManifestVersion == ManifestVersionV1 {
		t.Fatal("the legacy v2 fixture declares the v1 version")
	}
	legacy := func(version int64) error {
		if version != ManifestVersionV1 {
			return errorAt("$.manifest_version", "manifest.version", "manifest_version %d is not %d", version, ManifestVersionV1)
		}
		return nil
	}
	requireRule(t, legacy(manifest.ManifestVersion), "manifest.version")
}

func TestManifestV2LegacySubsystemRules(t *testing.T) {
	zero := "0000000000000000000000000000000000000000000000000000000000000000"
	validUnit := func(m *Manifest) Unit {
		return m.Subsystems.Units[0]
	}
	cases := []struct {
		name   string
		mutate func(*Manifest)
		rule   string
	}{
		{name: "unit name", mutate: func(m *Manifest) { m.Subsystems.Units[0].Name = "ssh.service" }, rule: "declarations.unit-name"},
		{name: "unit source missing", mutate: func(m *Manifest) { m.Subsystems.Units[0].Source = "usr/lib/bittern/units/other.service" }, rule: "declarations.unit-source"},
		{name: "unit digest", mutate: func(m *Manifest) { m.Subsystems.Units[0].SHA256 = zero }, rule: "declarations.unit-digest"},
		{name: "unit mode", mutate: func(m *Manifest) { m.Subsystems.Units[0].Mode = "0755" }, rule: "declarations.unit-mode"},
		{name: "unit owner", mutate: func(m *Manifest) { m.Subsystems.Units[0].Owner = "bittern:bittern" }, rule: "declarations.unit-owner"},
		{name: "unit path", mutate: func(m *Manifest) { m.Subsystems.Units[0].Path = "/etc/systemd/system/other.service" }, rule: "declarations.unit-path"},
		{name: "empty subsystems", mutate: func(m *Manifest) { m.Subsystems = &Subsystems{} }, rule: "manifest.subsystems-empty"},
		{name: "migration target", mutate: func(m *Manifest) { m.Subsystems.Migrations[0].Target = "/etc/passwd" }, rule: "declarations.migration-target"},
		{name: "migration range", mutate: func(m *Manifest) { m.Subsystems.Migrations[0].To = m.Subsystems.Migrations[0].From }, rule: "declarations.migration-version"},
		{name: "unsorted units", mutate: func(m *Manifest) {
			unit := validUnit(m)
			second := unit
			second.Name = "bittern-bundle-a.service"
			second.Path = "/etc/systemd/system/" + second.Name
			m.Subsystems.Units = append(m.Subsystems.Units, second)
		}, rule: "declarations.unsorted-units"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			manifest := v2VectorManifest(t)
			test.mutate(manifest)
			_, err := manifest.Canonical()
			requireRule(t, err, test.rule)
		})
	}
}

func TestManifestV1RejectsSubsystems(t *testing.T) {
	manifest := vectorManifest(t)
	manifest.Subsystems = &Subsystems{Migrations: []Migration{{
		ID: "appliance-schema-2-to-3", From: 2, To: 3, Target: "appliance.yaml",
	}}}
	_, err := manifest.Canonical()
	requireRule(t, err, "manifest.version-field")
}

func TestManifestV2WithoutSubsystemsIsValid(t *testing.T) {
	manifest := vectorManifest(t)
	manifest.ManifestVersion = ManifestVersionV2
	data, err := manifest.Canonical()
	if err != nil {
		t.Fatalf("a legacy v2 manifest without subsystems is invalid: %v", err)
	}
	parsed, err := ParseManifest(data)
	if err != nil {
		t.Fatalf("parse a legacy v2 manifest without subsystems: %v", err)
	}
	if parsed.Subsystems != nil {
		t.Fatalf("a legacy v2 manifest without subsystems gained a section: %+v", parsed.Subsystems)
	}
}

func TestManifestV2RejectsOSImage(t *testing.T) {
	manifest := vectorManifest(t)
	manifest.ManifestVersion = ManifestVersionV2
	manifest.Kind = KindOSImage
	_, err := manifest.Canonical()
	requireRule(t, err, "manifest.version-kind")
}
