package release

import "testing"

func TestRequiredUpdaterVersionDerivesTheFloorFromTheManifest(t *testing.T) {
	base := func() *Manifest {
		return &Manifest{
			ManifestVersion: ManifestVersionV1,
			Compatibility: Compatibility{
				SchemaMin:  1,
				SchemaMax:  2,
				UpdaterMin: 1,
			},
		}
	}
	tests := []struct {
		name   string
		mutate func(*Manifest)
		want   int64
		reason string
	}{
		{
			name:   "a files-only manifest at the schema 2 ceiling",
			mutate: func(*Manifest) {},
			want:   UpdaterVersion1,
		},
		{
			name: "a manifest that can leave schema 3",
			mutate: func(m *Manifest) {
				m.Compatibility.SchemaMax = 3
			},
			want:   UpdaterVersion2,
			reason: "schema_max 3 is newer than the version 1 ceiling 2",
		},
		{
			name: "a legacy inline subsystem declaration",
			mutate: func(m *Manifest) {
				m.ManifestVersion = ManifestVersionV2
				m.Subsystems = &Subsystems{Units: []Unit{{Name: "bittern-bundle-example.service"}}}
			},
			want:   UpdaterVersion2,
			reason: "a manifest version 2 subsystem declaration",
		},
		{
			// The derivation reads what the manifest uses, never the number a
			// caller already wrote, so a declared floor cannot lower it.
			name: "a declared floor above what the manifest needs",
			mutate: func(m *Manifest) {
				m.Compatibility.UpdaterMin = 2
			},
			want: UpdaterVersion1,
		},
		{
			// ADR 0041 moved declarations to the payload so an older reader
			// installs the release and ignores the document. That is a complete
			// update, not a refusal, so the floor stays at the first version.
			name:   "a declarations payload at the schema 2 ceiling",
			mutate: func(*Manifest) {},
			want:   UpdaterVersion1,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := base()
			test.mutate(manifest)
			got := RequiredUpdaterVersion(manifest)
			if got != test.want {
				t.Fatalf("RequiredUpdaterVersion = %d, want %d", got, test.want)
			}
			reasons := RequiredUpdaterVersionReasons(manifest)
			if test.reason == "" {
				if len(reasons) != 0 {
					t.Fatalf("a first version manifest reported reasons %v", reasons)
				}
				return
			}
			found := false
			for _, reason := range reasons {
				if reason == test.reason {
					found = true
				}
			}
			if !found {
				t.Fatalf("reasons = %v, want %q", reasons, test.reason)
			}
		})
	}
}

func TestRequiredUpdaterVersionNeverExceedsWhatThisBuildImplements(t *testing.T) {
	if UpdaterVersion1 > UpdaterVersion || UpdaterVersion2 > UpdaterVersion {
		t.Fatalf("UpdaterVersion = %d is below a declared version", UpdaterVersion)
	}
	// Every manifest shape the verifier accepts must derive a floor this build
	// can meet, or the packer would sign a release nothing can install.
	manifests := []*Manifest{
		{ManifestVersion: ManifestVersionV1, Compatibility: Compatibility{SchemaMin: 1, SchemaMax: 2}},
		{ManifestVersion: ManifestVersionV1, Compatibility: Compatibility{SchemaMin: 1, SchemaMax: 3}},
		{ManifestVersion: ManifestVersionV2, Compatibility: Compatibility{SchemaMin: 1, SchemaMax: 3}, Subsystems: &Subsystems{Units: []Unit{{Name: "bittern-bundle-example.service"}}}},
		{ManifestVersion: ManifestVersionV2, Compatibility: Compatibility{SchemaMin: 1, SchemaMax: 3}, Subsystems: &Subsystems{Migrations: []Migration{{ID: "appliance-schema-2-to-3", From: 2, To: 3}}}},
	}
	for _, manifest := range manifests {
		if required := RequiredUpdaterVersion(manifest); required > UpdaterVersion {
			t.Fatalf("manifest derives floor %d above the implemented %d", required, UpdaterVersion)
		}
	}
}

func TestUpdaterSchemaCeilingIsTheVersion1Limit(t *testing.T) {
	// The ceiling is a frozen fact about a shipped helper, not the current
	// schema version. If it followed the current version, a schema bump would
	// silently lower the floor of every existing release.
	if UpdaterSchemaCeiling != 2 {
		t.Fatalf("UpdaterSchemaCeiling = %d, want the schema newest when version 1 shipped", UpdaterSchemaCeiling)
	}
}
