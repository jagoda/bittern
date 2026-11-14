// Command bittern is the operator CLI. This POC build has two subcommands:
// read-only hardware detection and render-only configuration generation.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"bittern.invalid/agent/internal/apply"
	"bittern.invalid/agent/internal/firstboot"
	"bittern.invalid/agent/internal/hardware"
	"bittern.invalid/agent/internal/logging"
	"bittern.invalid/agent/internal/redact"
	"bittern.invalid/agent/internal/render"
)

const usage = `usage:
  bittern detect
  bittern render --config PATH --out DIR
  bittern first-boot [--state-root DIR] [--config-root DIR] [--live-root DIR] [--offline]
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}

	switch os.Args[1] {
	case "detect":
		if len(os.Args) != 2 {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		if err := runDetect(); err != nil {
			fmt.Fprintln(os.Stderr, "bittern detect:", err)
			os.Exit(1)
		}
	case "render":
		if err := runRender(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "bittern render:", err)
			os.Exit(1)
		}
	case "first-boot":
		if err := runFirstBoot(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "bittern first-boot:", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "bittern: unknown subcommand %q\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}

func runDetect() error {
	inventory := hardware.Detect(hardware.Roots{})
	data, err := json.MarshalIndent(inventory, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(data))
	fmt.Println()
	printSummary(inventory)
	return nil
}

func runRender(args []string) error {
	flags := flag.NewFlagSet("render", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	configPath := flags.String("config", "", "appliance.yaml to load and validate")
	outputDir := flags.String("out", "", "directory for the rendered file tree")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *configPath == "" || *outputDir == "" {
		return errors.New("--config and --out are required")
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}

	files, validationErrors, err := render.Generate(*configPath, *outputDir)
	if err != nil {
		return err
	}
	if len(validationErrors) > 0 {
		for _, validationError := range validationErrors {
			fmt.Fprintln(os.Stderr, validationError.Error())
		}
		return fmt.Errorf("validation failed for %s; no files written", *configPath)
	}

	fmt.Printf("rendered %d files under %s:\n", len(files), *outputDir)
	for _, file := range files {
		fmt.Printf("  %s\n", filepath.FromSlash(file.Path))
	}
	return nil
}

func runFirstBoot(args []string) error {
	flags := flag.NewFlagSet("first-boot", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	stateRoot := flags.String("state-root", "/var/lib/bittern", "state root for generations, journal and markers")
	configRoot := flags.String("config-root", "/etc/bittern", "directory for appliance.yaml and secrets.yaml")
	liveRoot := flags.String("live-root", "", "root for live configuration files (default /, or STATE_ROOT/live with --offline)")
	offline := flags.Bool("offline", false, "write files but skip systemd units and live network health checks")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}

	if *liveRoot == "" {
		if *offline {
			*liveRoot = filepath.Join(*stateRoot, "live")
		} else {
			*liveRoot = "/"
		}
	}

	system := apply.NewExecSystem()
	system.Offline = *offline
	options := firstboot.Options{
		StateRoot:  *stateRoot,
		ConfigRoot: *configRoot,
		LiveRoot:   *liveRoot,
		System:     system,
		Logger:     logging.PrintfLogger{Logger: logging.New(os.Stderr, redact.New())},
	}
	if *offline {
		options.Health = []apply.Probe{{
			Name: "offline-simulation",
			Kind: apply.ProbeOffline,
		}}
	}

	result, err := firstboot.Run(options)
	if err != nil {
		if result.SetupToken != "" {
			fmt.Printf("first boot did not complete. One-time setup token: %s\n", result.SetupToken)
			fmt.Println("The token is shown once for this install. First boot will retry on the next start.")
		}
		return err
	}
	printFirstBootResult(result, *offline)
	return nil
}

func printFirstBootResult(result firstboot.Result, offline bool) {
	if result.Status == "already-complete" {
		fmt.Printf("first boot already complete at generation %d (%s)\n", result.Generation, result.CompletedAt)
		fmt.Printf("  config: %s\n", result.ConfigPath)
		fmt.Printf("  secrets: %s (values not shown)\n", result.SecretsPath)
		return
	}

	fmt.Printf("first boot complete at generation %d\n", result.Generation)
	fmt.Printf("  config: %s\n", result.ConfigPath)
	fmt.Printf("  secrets: %s (values not shown)\n", result.SecretsPath)
	if result.CertificatePath != "" {
		fmt.Printf("  certificate: %s\n", result.CertificatePath)
		fmt.Printf("  SHA-256 fingerprint: %s\n", result.CertificateFingerprint)
	}
	if result.SetupToken != "" {
		// This is the one deliberate console print of the setup token. It is
		// not routed through the redacting logger, and the result field is
		// excluded from JSON so it cannot reach status or support output.
		fmt.Printf("  setup token: %s\n", result.SetupToken)
		fmt.Println("  The setup token is shown once. Enter it in the first-run wizard, then set the administrator password.")
	}
	if result.RecordingConfigured {
		fmt.Printf("  recording: %s (%s)\n", result.RecordingDisk, result.RecordingByID)
	} else {
		fmt.Println("  recording: unconfigured")
	}
	if result.NICRolesConfirmed {
		fmt.Println("  NIC roles: confident")
	} else {
		fmt.Println("  NIC roles: unconfirmed")
	}
	for _, note := range result.Notes {
		fmt.Printf("  note: %s\n", note)
	}
	for _, check := range result.Apply.Checks {
		line := fmt.Sprintf("  check %s: %s", check.Name, check.Status)
		if check.Reason != "" {
			line += " (" + check.Reason + ")"
		}
		fmt.Println(line)
	}
	for _, health := range result.Apply.Health {
		line := fmt.Sprintf("  health %s: %s", health.Name, health.Status)
		if health.Reason != "" {
			line += " (" + health.Reason + ")"
		}
		fmt.Println(line)
	}
	if offline {
		fmt.Println("  mode: offline simulation; systemd units and live network health were not exercised")
	}
}

func printSummary(inventory hardware.Inventory) {
	fmt.Println("Summary:")
	printNICSummary(inventory)
	printDiskSummary(inventory)
	fmt.Printf("  Detector: %s", inventory.Proposal.Detector)
	if reason := inventory.Accelerators.DetectorReason; reason != "" {
		fmt.Printf(" (%s)", reason)
	}
	fmt.Println()
	for _, note := range inventory.Notes {
		fmt.Printf("  Note: %s\n", note)
	}

	fmt.Println()
	fmt.Println(".link match lines:")
	printed := printLinkMatches(inventory)
	if !printed {
		fmt.Println("  (no physical NIC detected)")
	}
}

func printNICSummary(inventory hardware.Inventory) {
	if len(inventory.NICs) == 0 {
		fmt.Println("  NIC roles: unconfirmed (no physical NIC found)")
		return
	}
	if inventory.Proposal.NICRolesConfident {
		fmt.Printf("  NIC roles: confident lan0=%s cam0=%s\n",
			inventory.Proposal.LAN0, inventory.Proposal.CAM0)
		return
	}
	if inventory.Proposal.LAN0 != "" {
		fmt.Printf("  NIC roles: unconfirmed lan0=%s cam0=none (one physical NIC)\n",
			inventory.Proposal.LAN0)
		return
	}
	fmt.Println("  NIC roles: unconfirmed (need exactly two physical NICs with one link up)")
}

func printDiskSummary(inventory hardware.Inventory) {
	if inventory.Proposal.RecordingDisk == "" {
		fmt.Println("  Recording disk: none")
		printRecordingReason(inventory)
		return
	}
	disk, ok := findDisk(inventory, inventory.Proposal.RecordingDisk)
	if !ok {
		fmt.Printf("  Recording disk: %s\n", inventory.Proposal.RecordingDisk)
		printRecordingReason(inventory)
		return
	}
	byID := disk.ByID
	if byID == "" {
		byID = "not available"
	}
	fmt.Printf("  Recording disk: %s (%s, %s, by-id %s)\n",
		disk.Name, humanBytes(disk.SizeBytes), disk.Transport, byID)
	if inventory.Proposal.RecordingIsPOC {
		fmt.Println("  Recording note: USB candidate is a POC path, not the reference internal-drive path")
	}
	printRecordingReason(inventory)
}

func printRecordingReason(inventory hardware.Inventory) {
	if inventory.Proposal.RecordingDiskConfident {
		return
	}
	reason := inventory.Proposal.RecordingDiskReason
	if reason == "" {
		reason = "unverified candidate, do not format without checking"
	}
	fmt.Printf("  Recording note: %s\n", reason)
}

func printLinkMatches(inventory hardware.Inventory) bool {
	printed := false
	for _, nic := range inventory.NICs {
		role := ""
		switch nic.Name {
		case inventory.Proposal.LAN0:
			role = "lan0"
		case inventory.Proposal.CAM0:
			role = "cam0"
		}
		if role == "" {
			fmt.Printf("# %s: unassigned candidate; choose lan0 or cam0 in the runbook\n", nic.Name)
		} else {
			fmt.Printf("# /etc/systemd/network/10-%s.link\n", role)
		}
		fmt.Println("[Match]")
		fmt.Printf("MACAddress=%s\n", nic.MAC)
		fmt.Println()
		printed = true
	}
	return printed
}

func findDisk(inventory hardware.Inventory, name string) (hardware.Disk, bool) {
	for _, disk := range inventory.Disks {
		if disk.Name == name {
			return disk, true
		}
	}
	return hardware.Disk{}, false
}

func humanBytes(bytes uint64) string {
	const gib = 1 << 30
	if bytes >= gib {
		return fmt.Sprintf("%.1f GiB", float64(bytes)/gib)
	}
	const mib = 1 << 20
	return fmt.Sprintf("%.1f MiB", float64(bytes)/mib)
}
