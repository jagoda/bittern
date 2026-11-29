package release

import (
	"regexp"
	"strings"
)

// DeclarationsPath is the bundle-root-relative payload file that carries the
// subsystem declarations from ADR 0036 section 1, moved there by ADR 0041. It
// is an ordinary manifest file: the v1 manifest lists it in files with its
// size, digest, and mode, and payload.sha256 covers the archive that contains
// it. An agent that does not understand declarations installs it as a payload
// file and ignores it.
const DeclarationsPath = "usr/lib/bittern/subsystems.json"

// DeclarationsSchemaVersion is the field set of the declarations document.
// The manifest stays version 1; this version names the payload format only.
const DeclarationsSchemaVersion int64 = 1

// Declarations is the payload document that ADR 0036 section 1 defines. A
// bundle that carries it must declare at least one unit or migration.
type Declarations struct {
	SchemaVersion int64       `json:"schema_version"`
	Units         []Unit      `json:"units,omitempty"`
	Migrations    []Migration `json:"migrations,omitempty"`
}

// Unit is one bundle-declared systemd unit. Path is the live destination under
// /etc/systemd/system and Source is the payload file with the same digest and
// mode. Reload selects whether a change triggers systemctl daemon-reload; a
// missing value means true.
type Unit struct {
	Name    string `json:"name"`
	Source  string `json:"source"`
	Path    string `json:"path"`
	Mode    string `json:"mode"`
	Owner   string `json:"owner"`
	SHA256  string `json:"sha256"`
	Enabled bool   `json:"enabled"`
	Reload  *bool  `json:"reload,omitempty"`
}

// Migration is one typed migration the candidate agent implements. The unit
// delivery slice validates the declaration; the migration registry and
// persistence path are the existing appliance.yaml migration.
type Migration struct {
	ID     string `json:"id"`
	From   int64  `json:"from"`
	To     int64  `json:"to"`
	Target string `json:"target"`
}

var unitNameRE = regexp.MustCompile(`^bittern-bundle-[a-z0-9][a-z0-9-]{0,48}\.(service|timer)$`)
var migrationIDRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// ParseDeclarations parses a declarations document. The input must already be
// in the canonical form; a document that only re-encodes to it is rejected.
// The version is checked here, before any entry field is trusted. The caller
// validates the entries against the manifest file list and compatibility range
// with Validate.
func ParseDeclarations(data []byte) (*Declarations, error) {
	root, err := checkCanonical(data)
	if err != nil {
		return nil, err
	}
	declarations, err := decodeDeclarations(root)
	if err != nil {
		return nil, err
	}
	if err := declarations.validateVersion(); err != nil {
		return nil, err
	}
	return declarations, nil
}

// Canonical returns the canonical bytes of a declarations document and
// validates it against the manifest file list and compatibility range. This is
// the only writer of the form; release tooling must use it instead of encoding
// JSON by hand.
func (d *Declarations) Canonical(files []File, compatibility Compatibility) ([]byte, error) {
	if d == nil {
		return nil, errorAt("$", "declarations.missing", "the declarations are nil")
	}
	if err := d.Validate(files, compatibility); err != nil {
		return nil, err
	}
	value := map[string]any{
		"schema_version": d.SchemaVersion,
	}
	if len(d.Units) > 0 {
		units := make([]any, len(d.Units))
		for index, unit := range d.Units {
			encoded := map[string]any{
				"name":    unit.Name,
				"source":  unit.Source,
				"path":    unit.Path,
				"mode":    unit.Mode,
				"owner":   unit.Owner,
				"sha256":  unit.SHA256,
				"enabled": unit.Enabled,
			}
			if unit.Reload != nil {
				encoded["reload"] = *unit.Reload
			}
			units[index] = encoded
		}
		value["units"] = units
	}
	if len(d.Migrations) > 0 {
		migrations := make([]any, len(d.Migrations))
		for index, migration := range d.Migrations {
			migrations[index] = map[string]any{
				"id":     migration.ID,
				"from":   migration.From,
				"to":     migration.To,
				"target": migration.Target,
			}
		}
		value["migrations"] = migrations
	}
	return encodeValue(value)
}

// Validate checks the declarations against the manifest. Every declared unit
// source must already be in the payload file list with the same digest and
// mode, so a bundle that claims a unit it does not carry is refused.
func (d *Declarations) Validate(files []File, compatibility Compatibility) error {
	if d == nil {
		return errorAt("$", "declarations.missing", "the declarations are nil")
	}
	if err := d.validateVersion(); err != nil {
		return err
	}
	if len(d.Units) == 0 && len(d.Migrations) == 0 {
		return errorAt("$.units", "declarations.empty", "the declarations name no units or migrations")
	}
	return d.validateEntries(files, compatibility, "$.units", "$.migrations")
}

// validateEntries checks the unit and migration arrays against the manifest.
// The legacy version 2 manifest section uses the same rules with its own
// paths, so the two carriers cannot drift.
func (d *Declarations) validateEntries(files []File, compatibility Compatibility, unitsBase, migrationsBase string) error {
	fileByPath := make(map[string]File, len(files))
	for _, file := range files {
		fileByPath[file.Path] = file
	}
	previousPath := ""
	for index, unit := range d.Units {
		unitPath := indexPath(unitsBase, index)
		if !unitNameRE.MatchString(unit.Name) {
			return errorAt(childPath(unitPath, "name"), "declarations.unit-name", "unit name %q is not bittern-bundle-<name>.service or .timer", unit.Name)
		}
		if err := validateFilePath(unit.Source, childPath(unitPath, "source")); err != nil {
			return err
		}
		source, present := fileByPath[unit.Source]
		if !present {
			return errorAt(childPath(unitPath, "source"), "declarations.unit-source", "unit source %q is not in files", unit.Source)
		}
		if source.SHA256 != unit.SHA256 {
			return errorAt(childPath(unitPath, "sha256"), "declarations.unit-digest", "unit sha256 %s does not match file %s", unit.SHA256, source.SHA256)
		}
		if source.Mode != unit.Mode {
			return errorAt(childPath(unitPath, "mode"), "declarations.unit-mode", "unit mode %s does not match file mode %s", unit.Mode, source.Mode)
		}
		if unit.Mode != "0644" {
			return errorAt(childPath(unitPath, "mode"), "declarations.unit-mode", "unit mode %q is not 0644", unit.Mode)
		}
		if unit.Owner != "root:root" {
			return errorAt(childPath(unitPath, "owner"), "declarations.unit-owner", "unit owner %q is not root:root", unit.Owner)
		}
		if !sha256RE.MatchString(unit.SHA256) {
			return errorAt(childPath(unitPath, "sha256"), "declarations.unit-digest", "unit sha256 is not a lowercase SHA-256")
		}
		wantPath := "/etc/systemd/system/" + unit.Name
		if unit.Path != wantPath {
			return errorAt(childPath(unitPath, "path"), "declarations.unit-path", "unit path %q is not %q", unit.Path, wantPath)
		}
		if previousPath != "" {
			switch {
			case unit.Path == previousPath:
				return errorAt(childPath(unitPath, "path"), "declarations.duplicate-unit", "unit path %q appears twice", unit.Path)
			case unit.Path < previousPath:
				return errorAt(childPath(unitPath, "path"), "declarations.unsorted-units", "unit path %q is out of byte order after %q", unit.Path, previousPath)
			}
		}
		previousPath = unit.Path
	}
	previousID := ""
	for index, migration := range d.Migrations {
		migrationPath := indexPath(migrationsBase, index)
		if !migrationIDRE.MatchString(migration.ID) {
			return errorAt(childPath(migrationPath, "id"), "declarations.migration-id", "migration id %q is not lowercase ASCII with hyphens", migration.ID)
		}
		if migration.From < 0 || migration.To < 0 {
			return errorAt(migrationPath, "declarations.migration-version", "a migration version is negative")
		}
		if migration.To <= migration.From {
			return errorAt(childPath(migrationPath, "to"), "declarations.migration-version", "migration to %d is not greater than from %d", migration.To, migration.From)
		}
		if migration.From < compatibility.SchemaMin {
			return errorAt(childPath(migrationPath, "from"), "declarations.migration-schema", "migration from %d is below schema_min %d", migration.From, compatibility.SchemaMin)
		}
		if migration.To > compatibility.SchemaMax {
			return errorAt(childPath(migrationPath, "to"), "declarations.migration-schema", "migration to %d is above schema_max %d", migration.To, compatibility.SchemaMax)
		}
		if err := validateMigrationTarget(migration.Target, migrationsBase); err != nil {
			return err
		}
		if previousID != "" {
			switch {
			case migration.ID == previousID:
				return errorAt(childPath(migrationPath, "id"), "declarations.duplicate-migration", "migration id %q appears twice", migration.ID)
			case migration.ID < previousID:
				return errorAt(childPath(migrationPath, "id"), "declarations.unsorted-migrations", "migration id %q is out of byte order after %q", migration.ID, previousID)
			}
		}
		previousID = migration.ID
	}
	return nil
}

func (d *Declarations) validateVersion() error {
	if d.SchemaVersion != DeclarationsSchemaVersion {
		return errorAt("$.schema_version", "declarations.version", "declarations schema_version %d is not %d", d.SchemaVersion, DeclarationsSchemaVersion)
	}
	return nil
}

func decodeDeclarations(root map[string]any) (*Declarations, error) {
	if err := checkObjectFieldsOptional(root, "$", []string{"schema_version"}, []string{"units", "migrations"}); err != nil {
		return nil, err
	}
	declarations := &Declarations{}
	var err error
	if declarations.SchemaVersion, err = intField(root, "$", "schema_version"); err != nil {
		return nil, err
	}
	if rawUnits, present := root["units"]; present {
		items, ok := rawUnits.([]any)
		if !ok {
			return nil, errorAt("$.units", "declarations.type", "field %q is not an array", "units")
		}
		declarations.Units = make([]Unit, 0, len(items))
		for index, item := range items {
			unitPath := indexPath("$.units", index)
			object, err := objectValue(item, unitPath)
			if err != nil {
				return nil, err
			}
			if err := checkObjectFieldsOptional(object, unitPath, []string{
				"name", "source", "path", "mode", "owner", "sha256", "enabled",
			}, []string{"reload"}); err != nil {
				return nil, err
			}
			var unit Unit
			if unit.Name, err = stringField(object, unitPath, "name"); err != nil {
				return nil, err
			}
			if unit.Source, err = stringField(object, unitPath, "source"); err != nil {
				return nil, err
			}
			if unit.Path, err = stringField(object, unitPath, "path"); err != nil {
				return nil, err
			}
			if unit.Mode, err = stringField(object, unitPath, "mode"); err != nil {
				return nil, err
			}
			if unit.Owner, err = stringField(object, unitPath, "owner"); err != nil {
				return nil, err
			}
			if unit.SHA256, err = stringField(object, unitPath, "sha256"); err != nil {
				return nil, err
			}
			if unit.Enabled, err = boolField(object, unitPath, "enabled"); err != nil {
				return nil, err
			}
			if rawReload, present := object["reload"]; present {
				reload, ok := rawReload.(bool)
				if !ok {
					return nil, errorAt(childPath(unitPath, "reload"), "declarations.type", "field %q is not a boolean", "reload")
				}
				unit.Reload = &reload
			}
			declarations.Units = append(declarations.Units, unit)
		}
	}
	if rawMigrations, present := root["migrations"]; present {
		items, ok := rawMigrations.([]any)
		if !ok {
			return nil, errorAt("$.migrations", "declarations.type", "field %q is not an array", "migrations")
		}
		declarations.Migrations = make([]Migration, 0, len(items))
		for index, item := range items {
			migrationPath := indexPath("$.migrations", index)
			object, err := objectValue(item, migrationPath)
			if err != nil {
				return nil, err
			}
			if err := checkObjectFields(object, migrationPath, []string{"id", "from", "to", "target"}); err != nil {
				return nil, err
			}
			var migration Migration
			if migration.ID, err = stringField(object, migrationPath, "id"); err != nil {
				return nil, err
			}
			if migration.From, err = intField(object, migrationPath, "from"); err != nil {
				return nil, err
			}
			if migration.To, err = intField(object, migrationPath, "to"); err != nil {
				return nil, err
			}
			if migration.Target, err = stringField(object, migrationPath, "target"); err != nil {
				return nil, err
			}
			declarations.Migrations = append(declarations.Migrations, migration)
		}
	}
	return declarations, nil
}

func validateMigrationTarget(value, migrationsBase string) error {
	if value == "appliance.yaml" {
		return nil
	}
	if strings.HasPrefix(value, "bittern-data:") {
		name := strings.TrimPrefix(value, "bittern-data:")
		if migrationIDRE.MatchString(name) {
			return nil
		}
	}
	return errorAt(migrationsBase, "declarations.migration-target", "migration target %q is not appliance.yaml or bittern-data:<name>", value)
}
