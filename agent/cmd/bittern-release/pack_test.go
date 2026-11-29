package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"bittern.invalid/agent/internal/release"
)

// writeBundleTree writes a small built tree with a nested path and executable
// and data modes.
func writeBundleTree(t *testing.T) string {
	t.Helper()
	tree := t.TempDir()
	writeFile(t, filepath.Join(tree, "usr", "bin", "bittern"), []byte("#!/bin/sh\nbittern\n"), 0o755)
	writeFile(t, filepath.Join(tree, "usr", "bin", "bitternd"), []byte("#!/bin/sh\nbitternd\n"), 0o755)
	writeFile(t, filepath.Join(tree, "usr", "lib", "bittern", "version"), []byte("generation 31\n"), 0o644)
	return tree
}

// packArgs returns the full flag set for a deterministic pack.
func packArgs(tree, outDir, keyID string) []string {
	return []string{
		"pack",
		"--tree", tree,
		"--out", outDir,
		"--version", "0.0.0-beta.31",
		"--generation", "31",
		"--channel", release.ChannelBeta,
		"--source-commit", strings.Repeat("3", 40),
		"--key-id", keyID,
		"--os-generation-min", "1",
		"--os-generation-max", "1",
		"--schema-min", "1",
		"--schema-max", "2",
		"--updater-min", "1",
		"--created", "2026-11-22T00:00:00Z",
		"--epoch", "0",
	}
}

func TestPackBuildsDeterministicPayloadAndManifest(t *testing.T) {
	keyPath, trustDir, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	firstOut := t.TempDir()
	secondOut := t.TempDir()

	code, stdout, stderr := runCommand(t, "", packArgs(tree, firstOut, keyID)...)
	if code != exitOK {
		t.Fatalf("pack exited %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	code, _, stderr = runCommand(t, "", packArgs(tree, secondOut, keyID)...)
	if code != exitOK {
		t.Fatalf("the second pack exited %d: %s", code, stderr)
	}

	firstArchive := readFile(t, filepath.Join(firstOut, bundlePayloadName))
	secondArchive := readFile(t, filepath.Join(secondOut, bundlePayloadName))
	if !bytes.Equal(firstArchive, secondArchive) {
		t.Fatal("the same tree and arguments produced different payload bytes")
	}
	firstManifest := readFile(t, filepath.Join(firstOut, "manifest.json"))
	secondManifest := readFile(t, filepath.Join(secondOut, "manifest.json"))
	if !bytes.Equal(firstManifest, secondManifest) {
		t.Fatal("the same tree and arguments produced different manifest bytes")
	}

	manifest, err := release.ParseManifest(firstManifest)
	if err != nil {
		t.Fatalf("the packed manifest does not parse: %v", err)
	}
	if manifest.Payload.Filename != bundlePayloadName {
		t.Fatalf("payload.filename = %q, want %q", manifest.Payload.Filename, bundlePayloadName)
	}
	if manifest.Payload.Size != int64(len(firstArchive)) {
		t.Fatalf("payload.size = %d, want %d", manifest.Payload.Size, len(firstArchive))
	}
	if manifest.Payload.SHA256 != sha256Hex(firstArchive) {
		t.Fatalf("payload.sha256 = %s, want %s", manifest.Payload.SHA256, sha256Hex(firstArchive))
	}
	if manifest.Generation != 31 || manifest.Channel != release.ChannelBeta ||
		manifest.Version != "0.0.0-beta.31" || manifest.SourceCommit != strings.Repeat("3", 40) {
		t.Fatalf("unexpected manifest identity: %+v", manifest)
	}
	if manifest.Compatibility != (release.Compatibility{
		Arch:            release.ArchAMD64,
		OSGenerationMin: 1,
		OSGenerationMax: 1,
		SchemaMin:       1,
		SchemaMax:       2,
		UpdaterMin:      1,
	}) {
		t.Fatalf("unexpected compatibility: %+v", manifest.Compatibility)
	}

	entries := readBundleArchive(t, firstArchive)
	if len(entries) != len(manifest.Files) {
		t.Fatalf("archive has %d entries, manifest lists %d files", len(entries), len(manifest.Files))
	}
	for index, file := range manifest.Files {
		entry := entries[index]
		if entry.name != file.Path {
			t.Fatalf("archive entry %d is %q, manifest file is %q", index, entry.name, file.Path)
		}
		if entry.size != file.Size {
			t.Fatalf("archive entry %s is %d bytes, manifest says %d", file.Path, entry.size, file.Size)
		}
		if entry.sha256 != file.SHA256 {
			t.Fatalf("archive entry %s digest %s does not match the manifest %s", file.Path, entry.sha256, file.SHA256)
		}
		if entry.mode != file.Mode {
			t.Fatalf("archive entry %s mode %s does not match the manifest %s", file.Path, entry.mode, file.Mode)
		}
	}
	if len(entries) != 3 {
		t.Fatalf("archive has %d entries, want 3", len(entries))
	}
	if entries[0].name != "usr/bin/bittern" || entries[0].mode != "0755" {
		t.Fatalf("the archive is not sorted or lost the executable mode: %+v", entries[0])
	}

	// The packer never receives the private key; signing is the separate step.
	if _, err := os.Lstat(filepath.Join(firstOut, "manifest.json.sig")); !os.IsNotExist(err) {
		t.Fatalf("pack wrote a signature without a key: %v", err)
	}
	manifestPath := filepath.Join(firstOut, "manifest.json")
	code, stdout, stderr = runCommand(t, "", "sign", manifestPath, "--key", keyPath, "--yes")
	if code != exitOK {
		t.Fatalf("sign exited %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	code, stdout, stderr = runCommand(t, "", "verify", manifestPath, manifestPath+".sig", "--trust-dir", trustDir)
	if code != exitOK {
		t.Fatalf("verify rejected the packed manifest: %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestPackRejectsAnUnsafeTree(t *testing.T) {
	_, _, keyID := newReleaseKey(t)
	cases := []struct {
		name  string
		setup func(t *testing.T, tree string)
		want  string
	}{
		{
			name: "symlink",
			setup: func(t *testing.T, tree string) {
				target := filepath.Join(tree, "usr", "bin", "bittern")
				if err := os.Remove(target); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("bitternd", target); err != nil {
					t.Fatal(err)
				}
			},
			want: "symlink",
		},
		{
			name: "trust store path",
			setup: func(t *testing.T, tree string) {
				writeFile(t, filepath.Join(tree, "usr", "lib", "bittern", "trust", "release-keys", "x.pub"), []byte("x"), 0o644)
			},
			want: "trust",
		},
		{
			name: "empty tree",
			setup: func(t *testing.T, tree string) {
				if err := os.RemoveAll(filepath.Join(tree, "usr")); err != nil {
					t.Fatal(err)
				}
			},
			want: "no regular files",
		},
		{
			name: "unit target",
			setup: func(t *testing.T, tree string) {
				writeFile(t, filepath.Join(tree, "usr", "lib", "bittern", "units", "bittern-bundle-bad.service"),
					[]byte("[Service]\nExecStart=/bin/true\n\n[Install]\nWantedBy=graphical.target\n"), 0o644)
			},
			want: "WantedBy",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			tree := writeBundleTree(t)
			test.setup(t, tree)
			out := t.TempDir()
			code, _, stderr := runCommand(t, "", packArgs(tree, out, keyID)...)
			if code == exitOK {
				t.Fatalf("pack accepted a %s tree", test.name)
			}
			if !strings.Contains(stderr, test.want) {
				t.Fatalf("stderr does not contain %q:\n%s", test.want, stderr)
			}
			if _, err := os.Lstat(filepath.Join(out, bundlePayloadName)); !os.IsNotExist(err) {
				t.Fatalf("a rejected tree still wrote a payload: %v", err)
			}
		})
	}
}

func TestPackDryRunWritesNothing(t *testing.T) {
	_, _, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	out := filepath.Join(t.TempDir(), "missing-out")
	args := append(packArgs(tree, out, keyID), "--dry-run")
	code, stdout, stderr := runCommand(t, "", args...)
	if code != exitOK {
		t.Fatalf("pack --dry-run exited %d: %s", code, stderr)
	}
	if !strings.Contains(stdout, "dry run") || !strings.Contains(stdout, "sha256") {
		t.Fatalf("pack --dry-run did not report the planned payload:\n%s", stdout)
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatalf("pack --dry-run created the output directory: %v", err)
	}
}

func TestPackRemovesAStaleSignature(t *testing.T) {
	_, _, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	out := t.TempDir()
	code, _, stderr := runCommand(t, "", packArgs(tree, out, keyID)...)
	if code != exitOK {
		t.Fatalf("pack exited %d: %s", code, stderr)
	}
	signaturePath := filepath.Join(out, "manifest.json.sig")
	writeFile(t, signaturePath, bytes.Repeat([]byte{7}, 64), 0o644)
	code, _, stderr = runCommand(t, "", packArgs(tree, out, keyID)...)
	if code != exitOK {
		t.Fatalf("the second pack exited %d: %s", code, stderr)
	}
	if _, err := os.Lstat(signaturePath); !os.IsNotExist(err) {
		t.Fatalf("pack kept a signature that cannot describe the new manifest: %v", err)
	}
}

// archiveEntry is one regular file read back from the packed tar.
type archiveEntry struct {
	name   string
	mode   string
	size   int64
	sha256 string
}

// readBundleArchive reads the gzip tar and rejects any entry that is not a
// regular file, so the files-only rule is asserted rather than assumed.
func readBundleArchive(t *testing.T, data []byte) []archiveEntry {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("read the payload gzip stream: %v", err)
	}
	defer reader.Close()
	tarReader := tar.NewReader(reader)
	entries := make([]archiveEntry, 0)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read the payload tar: %v", err)
		}
		if header.Typeflag != tar.TypeReg {
			t.Fatalf("the payload contains a non-regular entry %s with type %d", header.Name, header.Typeflag)
		}
		digest := sha256.New()
		size, err := io.Copy(digest, tarReader)
		if err != nil {
			t.Fatalf("read the payload entry %s: %v", header.Name, err)
		}
		entries = append(entries, archiveEntry{
			name:   header.Name,
			mode:   "0" + strconvOctal(header.Mode),
			size:   size,
			sha256: hex.EncodeToString(digest.Sum(nil)),
		})
	}
	return entries
}

// strconvOctal returns three octal digits without a dependency on fmt.
func strconvOctal(mode int64) string {
	const digits = "01234567"
	value := mode & 0o777
	return string([]byte{
		digits[(value>>6)&0o7],
		digits[(value>>3)&0o7],
		digits[value&0o7],
	})
}

const packedUnitContent = `[Unit]
Description=Bittern bundle example

[Service]
Type=oneshot
ExecStart=/bin/true

[Install]
WantedBy=multi-user.target
`

func TestPackKeepsManifestV1AndCarriesDeclarationsInPayload(t *testing.T) {
	keyPath, trustDir, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	source := "usr/lib/bittern/units/bittern-bundle-example.service"
	writeFile(t, filepath.Join(tree, "usr", "lib", "bittern", "units", "bittern-bundle-example.service"), []byte(packedUnitContent), 0o644)
	out := t.TempDir()
	code, _, stderr := runCommand(t, "", packArgs(tree, out, keyID)...)
	if code != exitOK {
		t.Fatalf("pack exited %d: %s", code, stderr)
	}
	data := readFile(t, filepath.Join(out, "manifest.json"))
	manifest, err := release.ParseManifest(data)
	if err != nil {
		t.Fatalf("the packed manifest does not parse: %v", err)
	}
	if manifest.ManifestVersion != release.ManifestVersionV1 {
		t.Fatalf("manifest_version = %d, want 1 for every bundle", manifest.ManifestVersion)
	}
	if manifest.Subsystems != nil {
		t.Fatalf("the packed manifest carries a subsystems section: %+v", manifest.Subsystems)
	}
	if manifest.Compatibility.UpdaterMin != 1 {
		t.Fatalf("updater_min = %d, want 1 so a v1-only helper still installs the bundle", manifest.Compatibility.UpdaterMin)
	}
	entries := readBundleArchive(t, readFile(t, filepath.Join(out, bundlePayloadName)))
	byName := make(map[string]archiveEntry, len(entries))
	for _, entry := range entries {
		byName[entry.name] = entry
	}
	declarationsEntry, present := byName[release.DeclarationsPath]
	if !present {
		t.Fatalf("the payload does not carry %s: %+v", release.DeclarationsPath, entries)
	}
	var declarationsFile release.File
	for _, file := range manifest.Files {
		if file.Path == release.DeclarationsPath {
			declarationsFile = file
		}
	}
	if declarationsFile.Path == "" {
		t.Fatalf("the manifest files list does not name %s", release.DeclarationsPath)
	}
	if declarationsFile.Size != declarationsEntry.size || declarationsFile.SHA256 != declarationsEntry.sha256 || declarationsFile.Mode != "0644" {
		t.Fatalf("the declarations file entry does not match the payload: %+v vs %+v", declarationsFile, declarationsEntry)
	}
	declarationsBytes := readArchiveEntry(t, readFile(t, filepath.Join(out, bundlePayloadName)), release.DeclarationsPath)
	declarations, err := release.ParseDeclarations(declarationsBytes)
	if err != nil {
		t.Fatalf("parse the packed declarations: %v", err)
	}
	if err := declarations.Validate(manifest.Files, manifest.Compatibility); err != nil {
		t.Fatalf("the packed declarations do not match the manifest: %v", err)
	}
	if len(declarations.Units) != 1 {
		t.Fatalf("the packed declarations carry %d units, want 1", len(declarations.Units))
	}
	unit := declarations.Units[0]
	if unit.Name != "bittern-bundle-example.service" || unit.Source != source || unit.Path != "/etc/systemd/system/"+unit.Name {
		t.Fatalf("unexpected packed unit: %+v", unit)
	}
	if !unit.Enabled || unit.Mode != "0644" || unit.Owner != "root:root" {
		t.Fatalf("unexpected packed unit action: %+v", unit)
	}
	digest := sha256Hex([]byte(packedUnitContent))
	if unit.SHA256 != digest {
		t.Fatalf("unit digest = %s, want %s", unit.SHA256, digest)
	}

	// The signature covers the canonical manifest, which commits to the
	// declarations file through its digest and to the archive through
	// payload.sha256.
	manifestPath := filepath.Join(out, "manifest.json")
	code, _, stderr = runCommand(t, "", "sign", manifestPath, "--key", keyPath, "--yes")
	if code != exitOK {
		t.Fatalf("sign exited %d: %s", code, stderr)
	}
	code, _, stderr = runCommand(t, "", "verify", manifestPath, manifestPath+".sig", "--trust-dir", trustDir)
	if code != exitOK {
		t.Fatalf("verify rejected the declarations-bearing v1 manifest: %d\n%s", code, stderr)
	}
}

// v1ManifestFields is the exact top level field set of the manifest every
// generation before ADR 0041 understood. The stranded device in the field ran
// this reader and nothing newer. A regression test that lets this list grow to
// include "subsystems" or accepts manifest_version 2 is not testing the field
// case.
var v1ManifestFields = map[string]bool{
	"manifest_version": true,
	"kind":             true,
	"product":          true,
	"version":          true,
	"generation":       true,
	"channel":          true,
	"created":          true,
	"source_commit":    true,
	"signing":          true,
	"compatibility":    true,
	"payload":          true,
	"files":            true,
}

// TestV1OnlyAgentSeesVerifiesAndInstallsPackedRelease is the regression test
// for the manifest format wall. An agent that understands only manifest
// version 1 must see, verify, and install a release produced by the current
// tooling. It would have caught generation 11 before it stranded generation 7.
func TestV1OnlyAgentSeesVerifiesAndInstallsPackedRelease(t *testing.T) {
	keyPath, trustDir, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	writeFile(t, filepath.Join(tree, "usr", "lib", "bittern", "units", "bittern-bundle-example.service"), []byte(packedUnitContent), 0o644)
	out := t.TempDir()
	code, _, stderr := runCommand(t, "", packArgs(tree, out, keyID)...)
	if code != exitOK {
		t.Fatalf("pack exited %d: %s", code, stderr)
	}
	manifestPath := filepath.Join(out, "manifest.json")
	code, _, stderr = runCommand(t, "", "sign", manifestPath, "--key", keyPath, "--yes")
	if code != exitOK {
		t.Fatalf("sign exited %d: %s", code, stderr)
	}
	manifestBytes := readFile(t, manifestPath)
	signature := readFile(t, manifestPath+".sig")

	// See: the v1-only reader's field set and version rule accept the bytes.
	var top map[string]json.RawMessage
	if err := json.Unmarshal(manifestBytes, &top); err != nil {
		t.Fatalf("decode the packed manifest: %v", err)
	}
	for key := range top {
		if !v1ManifestFields[key] {
			t.Fatalf("the packed manifest has the field %q, which a version 1 reader refuses", key)
		}
	}
	for key := range v1ManifestFields {
		if _, present := top[key]; !present {
			t.Fatalf("the packed manifest is missing the version 1 field %q", key)
		}
	}
	var version int64
	if err := json.Unmarshal(top["manifest_version"], &version); err != nil {
		t.Fatalf("decode manifest_version: %v", err)
	}
	if version != 1 {
		t.Fatalf("manifest_version = %d, which a version 1 reader refuses", version)
	}
	var compatibility struct {
		UpdaterMin int64 `json:"updater_min"`
	}
	if err := json.Unmarshal(top["compatibility"], &compatibility); err != nil {
		t.Fatalf("decode compatibility: %v", err)
	}
	if compatibility.UpdaterMin > 1 {
		t.Fatalf("updater_min = %d, but a version 1 helper implements 1", compatibility.UpdaterMin)
	}

	// Verify: the same signature and payload gates the old agent runs.
	store, err := release.LoadTrustStore(trustDir, t.TempDir())
	if err != nil {
		t.Fatalf("load the trust store: %v", err)
	}
	payloadBytes := readFile(t, filepath.Join(out, bundlePayloadName))
	payloadDigest := sha256.Sum256(payloadBytes)
	manifest, err := release.Verify(manifestBytes, signature, store, release.VerifyOptions{
		ExpectedKind:        release.KindAppBundle,
		CommittedGeneration: manifestGeneration(t, manifestBytes) - 1,
		PayloadSize:         int64(len(payloadBytes)),
		PayloadSHA256:       payloadDigest,
	})
	if err != nil {
		t.Fatalf("a version 1 agent rejected the release: %v", err)
	}

	// Install: the old agent extracts the archive and requires the extracted
	// set to equal the manifest file list exactly. The declarations are an
	// ordinary file in that list, so they are installed and never parsed by an
	// agent that does not know them.
	entries := readBundleArchive(t, payloadBytes)
	if len(entries) != len(manifest.Files) {
		t.Fatalf("the archive carries %d files, the manifest lists %d", len(entries), len(manifest.Files))
	}
	for index, file := range manifest.Files {
		entry := entries[index]
		if entry.name != file.Path || entry.size != file.Size || entry.sha256 != file.SHA256 || entry.mode != file.Mode {
			t.Fatalf("archive entry %d %+v does not match the manifest file %+v", index, entry, file)
		}
	}
	found := false
	for _, file := range manifest.Files {
		if file.Path == "usr/lib/bittern/units/bittern-bundle-example.service" {
			found = true
		}
	}
	if !found {
		t.Fatal("the release does not carry the unit source its declarations name")
	}
	declarations, err := release.ParseDeclarations(readArchiveEntry(t, payloadBytes, release.DeclarationsPath))
	if err != nil {
		t.Fatalf("a version 2 agent cannot read the declarations: %v", err)
	}
	if err := declarations.Validate(manifest.Files, manifest.Compatibility); err != nil {
		t.Fatalf("the declarations are not authenticated by the packed manifest: %v", err)
	}
}

func TestPackKeepsManifestV1WithoutUnits(t *testing.T) {
	_, _, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	out := t.TempDir()
	code, _, stderr := runCommand(t, "", packArgs(tree, out, keyID)...)
	if code != exitOK {
		t.Fatalf("pack exited %d: %s", code, stderr)
	}
	manifest, err := release.ParseManifest(readFile(t, filepath.Join(out, "manifest.json")))
	if err != nil {
		t.Fatal(err)
	}
	if manifest.ManifestVersion != release.ManifestVersionV1 || manifest.Subsystems != nil {
		t.Fatalf("a bundle without units emitted version %d: %+v", manifest.ManifestVersion, manifest.Subsystems)
	}
	for _, file := range manifest.Files {
		if file.Path == release.DeclarationsPath {
			t.Fatal("a bundle without units still carries a declarations file")
		}
	}
}

func TestPackRefusesAHandWrittenDeclarationsFile(t *testing.T) {
	_, _, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	writeFile(t, filepath.Join(tree, "usr", "lib", "bittern", "subsystems.json"), []byte(`{"schema_version":1}`), 0o644)
	out := t.TempDir()
	code, _, stderr := runCommand(t, "", packArgs(tree, out, keyID)...)
	if code == exitOK {
		t.Fatal("pack accepted a tree with a hand-written declarations file")
	}
	if !strings.Contains(stderr, "generates it") {
		t.Fatalf("stderr does not name the generated file:\n%s", stderr)
	}
}

func manifestGeneration(t *testing.T, data []byte) int64 {
	t.Helper()
	manifest, err := release.ParseManifest(data)
	if err != nil {
		t.Fatalf("parse the manifest: %v", err)
	}
	return manifest.Generation
}

func readArchiveEntry(t *testing.T, data []byte, name string) []byte {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("read the payload gzip stream: %v", err)
	}
	defer reader.Close()
	tarReader := tar.NewReader(reader)
	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read the payload tar: %v", err)
		}
		if header.Name != name {
			continue
		}
		content, err := io.ReadAll(tarReader)
		if err != nil {
			t.Fatalf("read the payload entry %s: %v", name, err)
		}
		return content
	}
	t.Fatalf("the payload does not carry %s", name)
	return nil
}

// stripFlag removes a flag and its value so a test can exercise the derived
// default instead of a declared value.
func stripFlag(args []string, name string) []string {
	stripped := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		if args[index] == name {
			index++
			continue
		}
		stripped = append(stripped, args[index])
	}
	return stripped
}

// setFlag replaces the value of a flag the argument list already carries.
func setFlag(args []string, name, value string) []string {
	updated := append([]string(nil), args...)
	for index := 0; index < len(updated); index++ {
		if updated[index] == name && index+1 < len(updated) {
			updated[index+1] = value
			return updated
		}
	}
	return append(updated, name, value)
}

func TestPackDerivesTheMinimumBaselineFromTheRelease(t *testing.T) {
	for _, test := range []struct {
		name      string
		schemaMax string
		want      int64
	}{
		{name: "a release the first helper version can install", schemaMax: "2", want: release.UpdaterVersion1},
		{name: "a release that can leave schema 3", schemaMax: "3", want: release.UpdaterVersion2},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, keyID := newReleaseKey(t)
			tree := writeBundleTree(t)
			out := t.TempDir()
			args := setFlag(stripFlag(packArgs(tree, out, keyID), "--updater-min"), "--schema-max", test.schemaMax)
			code, stdout, stderr := runCommand(t, "", args...)
			if code != exitOK {
				t.Fatalf("pack exited %d: %s", code, stderr)
			}
			manifest, err := release.ParseManifest(readFile(t, filepath.Join(out, "manifest.json")))
			if err != nil {
				t.Fatalf("the packed manifest does not parse: %v", err)
			}
			if manifest.Compatibility.UpdaterMin != test.want {
				t.Fatalf("updater_min = %d, want the derived %d", manifest.Compatibility.UpdaterMin, test.want)
			}
			if !strings.Contains(stdout, "updater_min") {
				t.Fatalf("the pack summary does not report the floor:\n%s", stdout)
			}
		})
	}
}

func TestPackKeepsADeclaredFloorAboveTheDerivedOne(t *testing.T) {
	_, _, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	out := t.TempDir()
	args := setFlag(packArgs(tree, out, keyID), "--updater-min", "2")
	code, _, stderr := runCommand(t, "", args...)
	if code != exitOK {
		t.Fatalf("pack exited %d: %s", code, stderr)
	}
	manifest, err := release.ParseManifest(readFile(t, filepath.Join(out, "manifest.json")))
	if err != nil {
		t.Fatalf("the packed manifest does not parse: %v", err)
	}
	if manifest.Compatibility.UpdaterMin != 2 {
		t.Fatalf("updater_min = %d, want the declared 2", manifest.Compatibility.UpdaterMin)
	}
}

func TestPackRefusesAFloorNoBaselineCanMeet(t *testing.T) {
	_, _, keyID := newReleaseKey(t)
	tree := writeBundleTree(t)
	out := t.TempDir()
	tooHigh := strconv.FormatInt(release.UpdaterVersion+1, 10)
	args := setFlag(packArgs(tree, out, keyID), "--updater-min", tooHigh)
	code, _, stderr := runCommand(t, "", args...)
	if code == exitOK {
		t.Fatal("pack published a floor no baseline implements")
	}
	if !strings.Contains(stderr, "no baseline could install") {
		t.Fatalf("the refusal does not explain itself: %s", stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "manifest.json")); err == nil {
		t.Fatal("a refused pack left a manifest behind")
	}
}

func TestManifestRecordsTheDerivedFloor(t *testing.T) {
	_, _, keyID := newReleaseKey(t)
	dir := t.TempDir()
	payloadPath := filepath.Join(dir, "payload.tar.gz")
	writePayloadArchive(t, payloadPath, testPayloadEntries(), true)
	out := filepath.Join(dir, "manifest.json")
	args := stripFlag(setFlag(manifestArgs(payloadPath, out, keyID), "--schema-max", "3"), "--updater-min")
	code, stdout, stderr := runCommand(t, "", args...)
	if code != exitOK {
		t.Fatalf("manifest exited %d: %s", code, stderr)
	}
	manifest, err := release.ParseManifest(readFile(t, out))
	if err != nil {
		t.Fatalf("the written manifest does not parse: %v", err)
	}
	if manifest.Compatibility.UpdaterMin != release.UpdaterVersion2 {
		t.Fatalf("updater_min = %d, want the derived %d", manifest.Compatibility.UpdaterMin, release.UpdaterVersion2)
	}
	if !strings.Contains(stdout, "derived from") {
		t.Fatalf("the manifest summary does not say why the floor moved:\n%s", stdout)
	}
}
