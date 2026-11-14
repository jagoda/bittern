package main

import (
	"os"
	"path/filepath"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Dir(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find go.mod above the test directory")
		}
		dir = parent
	}
}

func TestRenderPOCExample(t *testing.T) {
	output := t.TempDir()
	configPath := filepath.Join(repoRoot(t), "schema", "examples", "poc-gk41.yaml")
	if err := runRender([]string{"--config", configPath, "--out", output}); err != nil {
		t.Fatal(err)
	}
	for _, relative := range []string{
		"chrony/chrony.conf",
		"dnsmasq/dnsmasq.conf",
		"networkd/10-cam0.network",
		"networkd/10-lan0.network",
		"nftables/bittern.nft",
	} {
		if _, err := os.Stat(filepath.Join(output, filepath.FromSlash(relative))); err != nil {
			t.Errorf("missing rendered file %s: %v", relative, err)
		}
	}
}

func TestRenderRefusesInvalidConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "invalid.yaml")
	if err := os.WriteFile(configPath, []byte("schema_version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "out")
	if err := runRender([]string{"--config", configPath, "--out", output}); err == nil {
		t.Fatal("invalid configuration was accepted")
	}
	entries, err := os.ReadDir(output)
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid configuration wrote %d files", len(entries))
	}
}

func TestRenderRequiresPaths(t *testing.T) {
	if err := runRender(nil); err == nil {
		t.Fatal("render without --config and --out was accepted")
	}
}

func TestFirstBootOffline(t *testing.T) {
	root := t.TempDir()
	stateRoot := filepath.Join(root, "state")
	configRoot := filepath.Join(root, "etc")
	liveRoot := filepath.Join(root, "live")
	if err := runFirstBoot([]string{
		"--offline",
		"--state-root", stateRoot,
		"--config-root", configRoot,
		"--live-root", liveRoot,
	}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(stateRoot, "first-boot.json"),
		filepath.Join(configRoot, "appliance.yaml"),
		filepath.Join(configRoot, "secrets.yaml"),
		filepath.Join(configRoot, "tls", "server.crt"),
		filepath.Join(liveRoot, "etc", "nftables.conf"),
	} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("first boot did not write %s: %v", path, err)
		}
	}
}
