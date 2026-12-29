package sshkeys

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

// ClearAuthorizedKeys atomically replaces the authoritative authorized_keys
// file with an empty root-owned file. A configuration or factory reset calls
// this so old keys do not survive a reset; the next apply renders from the
// reset configuration.
func ClearAuthorizedKeys(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("authorized_keys path is empty")
	}
	directory := filepath.Dir(path)
	if _, err := os.Lstat(directory); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(directory, 0o750); err != nil {
			return err
		}
		// sshd opens AuthorizedKeysFile as the target user, so a newly created
		// directory must stay root-owned and non-writable while being readable
		// by the dedicated bittern-admin group. The installer and tmpfiles
		// configuration own the same contract for existing directories.
		if info, statErr := os.Lstat(directory); statErr == nil && info.IsDir() &&
			info.Mode()&os.ModeSymlink == 0 && os.Geteuid() == 0 {
			if group, lookupErr := user.LookupGroup("bittern-admin"); lookupErr == nil {
				if gid, parseErr := strconv.Atoi(group.Gid); parseErr == nil {
					if chownErr := os.Chown(directory, 0, gid); chownErr != nil {
						return chownErr
					}
				}
			}
		}
	} else if err != nil {
		return err
	}
	if info, err := os.Lstat(directory); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("the authorized_keys directory is a symlink")
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return errors.New("authorized_keys is not a regular file")
		}
	}
	return writeResetFile(path, nil, 0o644)
}

// RegenerateHostKeys removes the existing SSH host key pairs and runs
// ssh-keygen -A to create new ones. The real reset transaction supplies the
// runner; nil runs /usr/bin/ssh-keygen. Refuses symlinks and non-regular files
// so a reset cannot delete something outside the host key set.
func RegenerateHostKeys(dir string, run func(name string, args ...string) error) error {
	if strings.TrimSpace(dir) == "" {
		dir = "/etc/ssh"
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return errors.New("the SSH host key directory is not a directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "ssh_host_") {
			continue
		}
		if !strings.HasSuffix(name, "_key") && !strings.HasSuffix(name, "_key.pub") {
			continue
		}
		path := filepath.Join(dir, name)
		entryInfo, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if entryInfo.Mode()&os.ModeSymlink != 0 || !entryInfo.Mode().IsRegular() {
			return errors.New("a host key path is not a regular file")
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	if run == nil {
		run = func(name string, args ...string) error {
			return exec.Command(name, args...).Run()
		}
	}
	if err := run("ssh-keygen", "-A"); err != nil {
		return err
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "ssh_host_") && strings.HasSuffix(entry.Name(), "_key.pub") {
			return nil
		}
	}
	return errors.New("ssh-keygen -A did not create a host public key")
}

func writeResetFile(path string, data []byte, mode os.FileMode) error {
	directory := filepath.Dir(path)
	temp, err := os.CreateTemp(directory, ".tmp-"+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}
	if err := temp.Chmod(mode); err != nil {
		cleanup()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		_ = os.Remove(tempName)
		return err
	}
	return nil
}
