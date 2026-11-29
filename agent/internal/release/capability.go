package release

import "fmt"

// Update helper versions. A version names a set of manifest and appliance
// behaviours that the update helper understands, not a build identifier. A
// build implements exactly one version, and that number is the single
// declaration shared by three consumers:
//
//   - the baseline reports it, so an owner and support can see what this
//     appliance's installer can do;
//   - the packer derives a release's compatibility.updater_min from what the
//     manifest uses, so a new requirement raises its own floor;
//   - the device refuses a manifest whose updater_min is higher than the
//     version it implements.
//
// Add a version only when a change ships behaviour the previous helper cannot
// perform. Reusing an existing version for new behaviour leaves old baselines
// believing they can install a release they cannot.
const (
	// UpdaterVersion1 is the files-only helper. It reads canonical manifest
	// version 1, installs a payload of regular files, and reads a configuration
	// document at or below schema version 2, which was the newest schema when
	// version 1 shipped. It refuses a newer document. A declarations document
	// in the payload is installed as an ordinary file and ignored, so it does
	// not by itself require a newer helper.
	UpdaterVersion1 int64 = 1
	// UpdaterVersion2 is the tolerant helper. It applies the declarations
	// document a bundle carries, so its units and migrations take effect, and
	// it reads a configuration document newer than its own schema version for
	// the stable fields the update path needs, so a schema another bundle
	// already migrated does not strand it.
	UpdaterVersion2 int64 = 2
	// UpdaterVersion is the update helper version this build implements.
	UpdaterVersion = UpdaterVersion2
)

// UpdaterSchemaCeiling is the newest configuration schema a version 1 helper
// reads. It is frozen with version 1 rather than following the current schema,
// because the version 1 helper is a build that already shipped when schema
// version 2 was the newest.
const UpdaterSchemaCeiling int64 = 2

// RequiredUpdaterVersion returns the oldest update helper that can install this
// manifest, derived from what the manifest uses.
//
// The device trusts the declared compatibility.updater_min. This function is
// the packer's rule, and it runs before the manifest is signed because a floor
// that understates the need cannot be corrected afterwards: every older
// baseline evaluates the number that was signed.
//
// A declarations document does not raise the floor. ADR 0041 moved the unit and
// migration declarations into the payload so an older helper installs the
// release and ignores the document, which is a completed update rather than a
// refusal. The schema range does raise it: the helper reads the configuration
// document the appliance already has before the candidate takes over, and a
// version 1 helper cannot read a document above its ceiling.
func RequiredUpdaterVersion(manifest *Manifest) int64 {
	if manifest == nil {
		return UpdaterVersion1
	}
	required := UpdaterVersion1
	if legacySubsystemDeclaration(manifest) {
		required = UpdaterVersion2
	}
	if manifest.Compatibility.SchemaMax > UpdaterSchemaCeiling {
		required = UpdaterVersion2
	}
	return required
}

// RequiredUpdaterVersionReasons lists the manifest facts that force the derived
// floor. An empty list means the manifest needs only the first helper version.
// The packer prints these so a release engineer sees why a release moved.
func RequiredUpdaterVersionReasons(manifest *Manifest) []string {
	if manifest == nil {
		return nil
	}
	reasons := make([]string, 0, 2)
	if legacySubsystemDeclaration(manifest) {
		reasons = append(reasons, fmt.Sprintf("a manifest version %d subsystem declaration", manifest.ManifestVersion))
	}
	if manifest.Compatibility.SchemaMax > UpdaterSchemaCeiling {
		reasons = append(reasons, fmt.Sprintf("schema_max %d is newer than the version 1 ceiling %d", manifest.Compatibility.SchemaMax, UpdaterSchemaCeiling))
	}
	return reasons
}

// legacySubsystemDeclaration reports whether the manifest carries the withdrawn
// version 2 declaration inline. Current tooling never writes it, but an
// already-published bundle still verifies and rolls back, and no version 1
// helper reads it.
func legacySubsystemDeclaration(manifest *Manifest) bool {
	return manifest.Subsystems != nil && (len(manifest.Subsystems.Units) > 0 || len(manifest.Subsystems.Migrations) > 0)
}
