package release

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

func declarationsFiles() []File {
	return []File{
		{
			Path:   "usr/lib/bittern/units/bittern-bundle-example.service",
			Size:   124,
			SHA256: "e082fe494bda1a6cd93285077b7e125ee7c27e90ba3bd2e23d28e8f9aed63950",
			Mode:   "0644",
		},
	}
}

func declarationsCompatibility() Compatibility {
	return Compatibility{
		Arch:            ArchAMD64,
		OSGenerationMin: 1,
		OSGenerationMax: 1,
		SchemaMin:       1,
		SchemaMax:       3,
		UpdaterMin:      1,
	}
}

func declarationsVector(t *testing.T) *Declarations {
	t.Helper()
	data := readVectorFileAt(t, declarationsDir, "declarations.json")
	declarations, err := ParseDeclarations(data)
	if err != nil {
		t.Fatalf("parse the declarations vector: %v", err)
	}
	return declarations
}

func TestDeclarationsVector(t *testing.T) {
	data := readVectorFileAt(t, declarationsDir, "declarations.json")
	if len(data) != 335 {
		t.Fatalf("declarations vector length = %d, want 335", len(data))
	}
	sum := sha256.Sum256(data)
	if got, want := hex.EncodeToString(sum[:]), "a7b828371bd4c0f1ff741f4f57f550d0a9a3505311e8aba4027f8908e80f338f"; got != want {
		t.Fatalf("declarations vector sha256 = %s, want %s", got, want)
	}
	fields := strings.Fields(string(readVectorFileAt(t, declarationsDir, "declarations.sha256")))
	if len(fields) != 2 || fields[0] != "a7b828371bd4c0f1ff741f4f57f550d0a9a3505311e8aba4027f8908e80f338f" {
		t.Fatalf("the declarations hash file is %q", fields)
	}
	declarations := declarationsVector(t)
	canonical, err := declarations.Canonical(declarationsFiles(), declarationsCompatibility())
	if err != nil {
		t.Fatalf("canonicalize the declarations vector: %v", err)
	}
	if !bytes.Equal(canonical, data) {
		t.Fatal("the declarations vector no longer canonicalizes to its checked-in bytes")
	}
}

func TestDeclarationsRejectUnknownSchemaVersion(t *testing.T) {
	declarations := declarationsVector(t)
	declarations.SchemaVersion = 2
	requireRule(t, func() error {
		_, err := declarations.Canonical(declarationsFiles(), declarationsCompatibility())
		return err
	}(), "declarations.version")
}

func TestDeclarationsRejectUnknownField(t *testing.T) {
	data := []byte(`{"extra":true,"schema_version":1,"units":[]}`)
	_, err := ParseDeclarations(data)
	requireRule(t, err, "manifest.unknown-field")
}

func TestDeclarationsRejectUnitSourceNotInFiles(t *testing.T) {
	// A bundle that claims a unit it does not carry is refused: the source
	// path must already be in the payload file list with the same digest.
	declarations := declarationsVector(t)
	declarations.Units[0].Source = "usr/lib/bittern/units/missing.service"
	requireRule(t, func() error {
		_, err := declarations.Canonical(declarationsFiles(), declarationsCompatibility())
		return err
	}(), "declarations.unit-source")
}

func TestDeclarationsRejectNonCanonicalBytes(t *testing.T) {
	// The input is valid JSON but not the canonical form, so it is refused
	// rather than re-encoded. The exact canonical rule depends on where the
	// parser stops; the class is what matters.
	data := []byte(`{"schema_version":1, "units":[]}`)
	_, err := ParseDeclarations(data)
	if err == nil {
		t.Fatal("a non-canonical declarations document was accepted")
	}
	var releaseErr *Error
	if !errors.As(err, &releaseErr) || !strings.HasPrefix(releaseErr.Rule, "canonical.") {
		t.Fatalf("rule = %v, want a canonical.* rule", err)
	}
}

func TestDeclarationsRejectEmptyDocument(t *testing.T) {
	declarations := &Declarations{SchemaVersion: DeclarationsSchemaVersion}
	requireRule(t, func() error {
		_, err := declarations.Canonical(nil, declarationsCompatibility())
		return err
	}(), "declarations.empty")
}

func TestDeclarationsRules(t *testing.T) {
	zero := strings.Repeat("0", 64)
	cases := []struct {
		name   string
		mutate func(*Declarations)
		rule   string
	}{
		{name: "unit name", mutate: func(d *Declarations) { d.Units[0].Name = "ssh.service" }, rule: "declarations.unit-name"},
		{name: "unit digest", mutate: func(d *Declarations) { d.Units[0].SHA256 = zero }, rule: "declarations.unit-digest"},
		{name: "unit mode", mutate: func(d *Declarations) { d.Units[0].Mode = "0755" }, rule: "declarations.unit-mode"},
		{name: "unit owner", mutate: func(d *Declarations) { d.Units[0].Owner = "bittern:bittern" }, rule: "declarations.unit-owner"},
		{name: "unit path", mutate: func(d *Declarations) { d.Units[0].Path = "/etc/systemd/system/other.service" }, rule: "declarations.unit-path"},
		{name: "unit source traversal", mutate: func(d *Declarations) { d.Units[0].Source = "../etc/passwd" }, rule: "manifest.path"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			declarations := declarationsVector(t)
			test.mutate(declarations)
			_, err := declarations.Canonical(declarationsFiles(), declarationsCompatibility())
			requireRule(t, err, test.rule)
		})
	}
}

func TestDeclarationsSortMigrations(t *testing.T) {
	declarations := &Declarations{
		SchemaVersion: DeclarationsSchemaVersion,
		Migrations: []Migration{
			{ID: "appliance-schema-2-to-3", From: 2, To: 3, Target: "appliance.yaml"},
			{ID: "appliance-schema-1-to-2", From: 1, To: 2, Target: "appliance.yaml"},
		},
	}
	requireRule(t, func() error {
		_, err := declarations.Canonical(nil, declarationsCompatibility())
		return err
	}(), "declarations.unsorted-migrations")
}
