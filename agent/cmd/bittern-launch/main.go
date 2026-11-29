// Command bittern-launch is the fixed launcher for the operator CLI, the agent,
// and the update helper. The kit installs it as /usr/bin/bittern for the CLI,
// /usr/libexec/bittern/bitternd for bitternd.service, and
// /usr/libexec/bittern/bittern-update for bittern-update.service. The installed
// name selects the profile: the CLI and helper resolve usr/bin/bittern, the
// agent resolves usr/bin/bitternd, and all three fall back to the installed
// baseline.
//
// The launcher takes the program's own arguments and passes them through. It
// has no flags of its own and reads no environment-derived path.
package main

import (
	"fmt"
	"os"

	"bittern.invalid/agent/internal/launcher"
)

func main() {
	if err := launcher.RunInstalled(os.Args[0], os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "bittern-launch:", err)
		os.Exit(1)
	}
}
