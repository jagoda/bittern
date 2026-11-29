package main

import (
	"fmt"
	"io"

	"bittern.invalid/agent/internal/release"
)

// runInstallerLevel prints the update helper version this build implements.
//
// It exists so a build script can stamp the number into a preparation kit
// without repeating it. The kit VERSION file is where an installed baseline
// reports what its installer can do, and a hand-copied number there would drift
// from the number the device compares with a manifest.
func runInstallerLevel(args []string, stdout, stderr io.Writer) int {
	if len(args) != 0 {
		fmt.Fprintf(stderr, "installer-level: unexpected arguments: %v\n", args)
		return exitUsage
	}
	fmt.Fprintf(stdout, "%d\n", release.UpdaterVersion)
	return exitOK
}
