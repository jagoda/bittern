package timezone

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	zoneDir := filepath.Join(root, "usr/share/zoneinfo")
	if err := os.MkdirAll(zoneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Europe", "Etc", "UTC"} {
		source := filepath.Join("/usr/share/zoneinfo", name)
		if _, err := os.Stat(source); err != nil {
			t.Skipf("host tzdata is missing %s: %v", source, err)
		}
		if err := os.Symlink(source, filepath.Join(zoneDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestApplySystemWritesZoneAndSymlink(t *testing.T) {
	root := testRoot(t)
	if err := ApplySystem(root, "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "etc/timezone"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "Europe/Berlin\n" {
		t.Fatalf("/etc/timezone = %q", data)
	}
	target, err := os.Readlink(filepath.Join(root, "etc/localtime"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(target, "/usr/share/zoneinfo/Europe/Berlin") {
		t.Fatalf("/etc/localtime -> %q", target)
	}
	if got := SystemZone(root); got != "Europe/Berlin" {
		t.Fatalf("SystemZone = %q", got)
	}
}

func TestApplySystemIsIdempotentAndRejectsUnknownZones(t *testing.T) {
	root := testRoot(t)
	for index := 0; index < 2; index++ {
		if err := ApplySystem(root, "Europe/Berlin"); err != nil {
			t.Fatalf("apply %d: %v", index, err)
		}
	}
	if err := ApplySystem(root, "Mars/Olympus_Mons"); err == nil {
		t.Fatal("unknown zone was accepted")
	}
	if got := SystemZone(root); got != "Europe/Berlin" {
		t.Fatalf("SystemZone after a refused write = %q", got)
	}
}
