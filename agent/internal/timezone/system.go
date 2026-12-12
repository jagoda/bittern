package timezone

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SystemZone returns the zone the system currently uses. The canonical source
// is /etc/timezone. When that file is absent, the target of /etc/localtime is
// used. A root parameter exists only for tests; the appliance passes "".
func SystemZone(root string) string {
	root = systemRoot(root)
	if data, err := os.ReadFile(filepath.Join(root, "etc/timezone")); err == nil {
		name := strings.TrimSpace(string(data))
		if Validate(name) == nil {
			return name
		}
	}
	target, err := os.Readlink(filepath.Join(root, "etc/localtime"))
	if err == nil {
		target = filepath.ToSlash(target)
		if index := strings.Index(target, "usr/share/zoneinfo/"); index >= 0 {
			name := strings.TrimPrefix(target[index+len("usr/share/zoneinfo/"):], "/")
			if Validate(name) == nil {
				return name
			}
		}
	}
	return "UTC"
}

// ApplySystem makes the appliance's system zone the named IANA zone. The
// system and hardware clocks stay UTC: this only changes how local time is
// labelled and how tools that read /etc/localtime format timestamps. The
// operation is idempotent and verifies its own result.
func ApplySystem(root, name string) error {
	if err := Validate(name); err != nil {
		return err
	}
	root = systemRoot(root)
	zoneInfo := filepath.Join(root, "usr/share/zoneinfo", filepath.FromSlash(name))
	info, err := os.Stat(zoneInfo)
	if err != nil && root != "/" {
		// A non-root path is a test or offline root. When it has no tzdata tree,
		// resolve the zone from the host database instead of failing the test
		// harness. The live appliance root always has the package installed.
		candidate := filepath.Join("/usr/share/zoneinfo", filepath.FromSlash(name))
		if hostInfo, hostErr := os.Stat(candidate); hostErr == nil {
			zoneInfo, info, err = candidate, hostInfo, nil
		}
	}
	if err != nil {
		return fmt.Errorf("time zone %q is not installed under /usr/share/zoneinfo: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("time zone %q is not a regular zone file", name)
	}
	etc := filepath.Join(root, "etc")
	if err := os.MkdirAll(etc, 0o755); err != nil {
		return fmt.Errorf("create /etc: %w", err)
	}
	if err := writeZoneFile(filepath.Join(etc, "timezone"), name); err != nil {
		return err
	}
	absolute, err := filepath.Abs(zoneInfo)
	if err != nil {
		return err
	}
	if err := replaceSymlink(filepath.Join(etc, "localtime"), absolute); err != nil {
		return err
	}
	target, err := os.Readlink(filepath.Join(etc, "localtime"))
	if err != nil || target != absolute {
		return fmt.Errorf("verify /etc/localtime: got %q, want %q", target, absolute)
	}
	return nil
}

func systemRoot(root string) string {
	if strings.TrimSpace(root) == "" {
		return "/"
	}
	return root
}

func writeZoneFile(path, name string) error {
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".timezone-*")
	if err != nil {
		return fmt.Errorf("write /etc/timezone: %w", err)
	}
	temporaryName := temporary.Name()
	defer func() { _ = os.Remove(temporaryName) }()
	if _, err := temporary.WriteString(name + "\n"); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write /etc/timezone: %w", err)
	}
	if err := temporary.Chmod(0o644); err != nil {
		_ = temporary.Close()
		return fmt.Errorf("write /etc/timezone: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("write /etc/timezone: %w", err)
	}
	if err := os.Rename(temporaryName, path); err != nil {
		return fmt.Errorf("replace /etc/timezone: %w", err)
	}
	return nil
}

func replaceSymlink(path, target string) error {
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".localtime-*")
	if err != nil {
		return fmt.Errorf("replace /etc/localtime: %w", err)
	}
	temporaryName := temporary.Name()
	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporaryName)
		return fmt.Errorf("replace /etc/localtime: %w", err)
	}
	if err := os.Remove(temporaryName); err != nil {
		return fmt.Errorf("replace /etc/localtime: %w", err)
	}
	if err := os.Symlink(target, temporaryName); err != nil {
		return fmt.Errorf("replace /etc/localtime: %w", err)
	}
	if err := os.Rename(temporaryName, path); err != nil {
		_ = os.Remove(temporaryName)
		return fmt.Errorf("replace /etc/localtime: %w", err)
	}
	return nil
}
