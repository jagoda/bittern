package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"bittern.invalid/agent/internal/config"
	secretstore "bittern.invalid/agent/internal/secrets"
	"bittern.invalid/agent/internal/wgctl"
	"bittern.invalid/agent/internal/wireguard"
)

var wireguardController = wgctl.NewController()

const defaultWireGuardConfigPath = "/etc/bittern/appliance.yaml"
const defaultWireGuardSecretsPath = "/etc/bittern/secrets.yaml"

func runWireguard(args []string) error {
	if len(args) == 0 {
		return errors.New("wireguard needs a subcommand: up, down, or status")
	}
	switch args[0] {
	case "up":
		return runWireguardUp(args[1:])
	case "down":
		return runWireguardDown(args[1:])
	case "status":
		return runWireguardStatus(args[1:])
	default:
		return fmt.Errorf("unknown wireguard subcommand %q", args[0])
	}
}

type wireguardFlags struct {
	configPath  string
	secretsPath string
	json        bool
}

func parseWireguardFlags(name string, args []string) (wireguardFlags, error) {
	flags := flag.NewFlagSet("wireguard "+name, flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	configPath := flags.String("config", defaultWireGuardConfigPath, "appliance.yaml path")
	secretsPath := flags.String("secrets", defaultWireGuardSecretsPath, "secrets.yaml path")
	asJSON := flags.Bool("json", false, "print the status as JSON")
	if err := flags.Parse(args); err != nil {
		return wireguardFlags{}, err
	}
	if flags.NArg() != 0 {
		return wireguardFlags{}, fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	return wireguardFlags{configPath: *configPath, secretsPath: *secretsPath, json: *asJSON}, nil
}

func runWireguardUp(args []string) error {
	options, err := parseWireguardFlags("up", args)
	if err != nil {
		return err
	}
	configuration, validationErrors := config.Load(options.configPath)
	if len(validationErrors) > 0 || configuration == nil {
		return fmt.Errorf("the appliance configuration is invalid: %s", firstConfigError(validationErrors))
	}
	if !configuration.RemoteAccess.WireGuard.Enabled {
		return wireguardController.Down()
	}
	document, err := secretstore.Load(options.secretsPath)
	if err != nil {
		return fmt.Errorf("read the WireGuard secrets: %w", err)
	}
	return wireguardController.Up(configuration.RemoteAccess.WireGuard, document)
}

func runWireguardDown(args []string) error {
	options, err := parseWireguardFlags("down", args)
	if err != nil {
		return err
	}
	// Teardown must succeed even if the configuration was removed or is no
	// longer valid; it touches only the product-owned link, table, and rule.
	if configuration, validationErrors := config.Load(options.configPath); len(validationErrors) == 0 && configuration != nil {
		if !configuration.RemoteAccess.WireGuard.Enabled {
			return wireguardController.Down()
		}
	}
	return wireguardController.Down()
}

func runWireguardStatus(args []string) error {
	options, err := parseWireguardFlags("status", args)
	if err != nil {
		return err
	}
	configuration, validationErrors := config.Load(options.configPath)
	if len(validationErrors) > 0 || configuration == nil {
		return fmt.Errorf("the appliance configuration is invalid: %s", firstConfigError(validationErrors))
	}
	wg := configuration.RemoteAccess.WireGuard
	result := struct {
		Configured    bool   `json:"configured"`
		Enabled       bool   `json:"enabled"`
		Interface     string `json:"interface"`
		InterfaceUp   bool   `json:"interface_up"`
		LastHandshake string `json:"last_handshake,omitempty"`
		PeerPublicKey string `json:"peer_public_key,omitempty"`
		Endpoint      string `json:"endpoint,omitempty"`
		Error         string `json:"error,omitempty"`
	}{
		Configured:    wg.Configured(),
		Enabled:       wg.Enabled,
		Interface:     configInterfaceName(),
		PeerPublicKey: wg.PeerPublicKeyValue(),
		Endpoint:      wg.EndpointValue(),
	}
	if wg.Enabled {
		status := wireguardController.ReadStatus(wg)
		result.InterfaceUp = status.InterfaceUp
		result.Error = status.Error
		if status.LastHandshake != nil {
			result.LastHandshake = status.LastHandshake.UTC().Format("2006-01-02T15:04:05Z")
		}
	}
	if options.json {
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	}
	fmt.Printf("configured: %t\n", result.Configured)
	fmt.Printf("enabled: %t\n", result.Enabled)
	fmt.Printf("interface: %s\n", result.Interface)
	fmt.Printf("interface up: %t\n", result.InterfaceUp)
	if result.LastHandshake != "" {
		fmt.Printf("last handshake: %s\n", result.LastHandshake)
	} else {
		fmt.Println("last handshake: never")
	}
	if result.Endpoint != "" {
		fmt.Printf("endpoint: %s\n", result.Endpoint)
	}
	if result.Error != "" {
		fmt.Printf("error: %s\n", strings.TrimSpace(result.Error))
	}
	return nil
}

func firstConfigError(validationErrors []config.Error) string {
	if len(validationErrors) == 0 {
		return "unknown error"
	}
	return validationErrors[0].Error()
}

func configInterfaceName() string {
	return wireguard.InterfaceName
}
