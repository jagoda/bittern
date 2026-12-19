// Package wgctl configures the kernel WireGuard interface for the opt-in
// remote-access feature. It reads private and preshared keys from
// secrets.yaml at runtime and passes them to wg over stdin only: key material
// is never placed on a command line, written to a temporary file, logged, or
// rendered.
package wgctl

import (
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/secrets"
	"bittern.invalid/agent/internal/wireguard"
)

const (
	commandTimeout = 30 * time.Second
	rulePriority   = 51820
)

// Runner runs one command with optional stdin. The production implementation
// is ExecRunner; tests replace it with a fake that records every invocation.
type Runner interface {
	Run(ctx context.Context, name string, args []string, stdin []byte) (string, error)
}

// ExecRunner runs the real ip and wg tools with a bounded timeout.
type ExecRunner struct{}

// Run executes one command. Stdin is used only for the wg configuration that
// carries the runtime keys; it is never included in error text.
func (ExecRunner) Run(ctx context.Context, name string, args []string, stdin []byte) (string, error) {
	commandContext, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	command := exec.CommandContext(commandContext, name, args...)
	command.Stdin = bytes.NewReader(stdin)
	output, err := command.CombinedOutput()
	return string(output), err
}

// Status is the read-only observation of the WireGuard interface.
type Status struct {
	InterfaceUp   bool       `json:"interface_up"`
	LastHandshake *time.Time `json:"last_handshake,omitempty"`
	PeerPublicKey string     `json:"peer_public_key,omitempty"`
	Endpoint      string     `json:"endpoint,omitempty"`
	Error         string     `json:"error,omitempty"`
}

// Controller owns the wg0 interface, its dedicated policy-routing table, and
// its rules. The main routing table and DNS are never modified.
type Controller struct {
	Runner   Runner
	LinkName string
	Table    int
}

// NewController returns a controller using the real kernel tools.
func NewController() *Controller {
	return &Controller{Runner: ExecRunner{}, LinkName: wireguard.InterfaceName, Table: wireguard.TableID}
}

func (c *Controller) runner() Runner {
	if c == nil || c.Runner == nil {
		return ExecRunner{}
	}
	return c.Runner
}

func (c *Controller) linkName() string {
	if c == nil || strings.TrimSpace(c.LinkName) == "" {
		return wireguard.InterfaceName
	}
	return c.LinkName
}

func (c *Controller) table() int {
	if c == nil || c.Table == 0 {
		return wireguard.TableID
	}
	return c.Table
}

// Up enables the interface, configures its peer, assigns the tunnel address,
// installs routes only in the dedicated table, and adds a policy rule scoped
// to the tunnel source address. Any failure tears the partial state down so
// normal appliance networking is left untouched.
func (c *Controller) Up(wg config.WireGuard, document secrets.Document) error {
	if !wg.Enabled {
		return c.Down()
	}
	address := strings.TrimSpace(wg.AddressValue())
	prefix, err := wireguard.ValidateAddress(address)
	if err != nil {
		return fmt.Errorf("wireguard: %w", err)
	}
	peerKey := strings.TrimSpace(wg.PeerPublicKeyValue())
	if err := wireguard.ValidateKey(peerKey); err != nil {
		return fmt.Errorf("wireguard: peer public key: %w", err)
	}
	endpoint := strings.TrimSpace(wg.EndpointValue())
	if err := wireguard.ValidateEndpoint(endpoint); err != nil {
		return fmt.Errorf("wireguard: %w", err)
	}
	if len(wg.AllowedIPs) == 0 {
		return fmt.Errorf("wireguard: at least one allowed IP is required")
	}
	allowed := make([]netip.Prefix, 0, len(wg.AllowedIPs))
	for _, raw := range wg.AllowedIPs {
		allowedPrefix, err := wireguard.ValidateAllowedIP(raw)
		if err != nil {
			return fmt.Errorf("wireguard: %w", err)
		}
		allowed = append(allowed, allowedPrefix)
	}
	privateKey := strings.TrimSpace(document.WireGuardPrivateKey())
	if err := wireguard.ValidateKey(privateKey); err != nil {
		return fmt.Errorf("wireguard: the private key in secrets.yaml is missing or invalid")
	}
	presharedKey := ""
	if wg.PresharedKey {
		presharedKey = strings.TrimSpace(document.WireGuardPresharedKey())
		if err := wireguard.ValidateKey(presharedKey); err != nil {
			return fmt.Errorf("wireguard: the preshared key in secrets.yaml is missing or invalid")
		}
	}
	secretValues := []string{privateKey}
	if presharedKey != "" {
		secretValues = append(secretValues, presharedKey)
	}
	sanitize := func(message string) string {
		for _, value := range secretValues {
			if value != "" {
				message = strings.ReplaceAll(message, value, "[REDACTED]")
			}
		}
		return message
	}
	run := func(name string, args []string, stdin []byte) error {
		output, err := c.runner().Run(context.Background(), name, args, stdin)
		if err != nil {
			message := strings.TrimSpace(output)
			if message == "" {
				message = err.Error()
			}
			return fmt.Errorf("%s %s: %s", name, strings.Join(args, " "), sanitize(message))
		}
		return nil
	}

	// Start from a clean slate so a crash or a previous partial start cannot
	// leave stale rules or a conflicting interface behind. Teardown errors are
	// expected when nothing exists and are ignored.
	c.teardown()

	if err := run("ip", []string{"link", "add", "dev", c.linkName(), "type", "wireguard"}, nil); err != nil {
		return err
	}
	cleanupOnError := func(cause error) error {
		c.teardown()
		return cause
	}
	interfaceConfig := buildSetConf(wg, privateKey, presharedKey, endpoint, allowed)
	if err := run("wg", []string{"setconf", c.linkName(), "/dev/stdin"}, []byte(interfaceConfig)); err != nil {
		return cleanupOnError(err)
	}
	if err := run("ip", []string{"address", "replace", prefix.String(), "dev", c.linkName()}, nil); err != nil {
		return cleanupOnError(err)
	}
	if err := run("ip", []string{"link", "set", "dev", c.linkName(), "up"}, nil); err != nil {
		return cleanupOnError(err)
	}
	for _, allowedPrefix := range allowed {
		family := "-4"
		if allowedPrefix.Addr().Is6() {
			family = "-6"
		}
		if err := run("ip", []string{family, "route", "replace", allowedPrefix.String(), "dev", c.linkName(), "table", strconv.Itoa(c.table())}, nil); err != nil {
			return cleanupOnError(err)
		}
	}
	family := "-4"
	if prefix.Addr().Is6() {
		family = "-6"
	}
	ruleArgs := []string{family, "rule", "add", "pref", strconv.Itoa(rulePriority), "from", prefix.Addr().String(), "lookup", strconv.Itoa(c.table())}
	if err := run("ip", ruleArgs, nil); err != nil {
		return cleanupOnError(err)
	}
	return nil
}

// Down removes the product-owned policy rules, dedicated-table routes, and the
// wg0 interface. It is idempotent and never touches the main routing table or
// any address on another interface.
func (c *Controller) Down() error {
	c.teardown()
	return nil
}

func (c *Controller) teardown() {
	runner := c.runner()
	link := c.linkName()
	table := strconv.Itoa(c.table())
	priority := strconv.Itoa(rulePriority)
	ignore := func(name string, args []string) {
		_, _ = runner.Run(context.Background(), name, args, nil)
	}
	// Delete the scoped rule before flushing its table and removing the link.
	// Only the product-owned preference is touched, never the main table.
	ignore("ip", []string{"-4", "rule", "del", "pref", priority})
	ignore("ip", []string{"-6", "rule", "del", "pref", priority})
	ignore("ip", []string{"-4", "route", "flush", "table", table})
	ignore("ip", []string{"-6", "route", "flush", "table", table})
	ignore("ip", []string{"link", "del", "dev", link})
}

func buildSetConf(wg config.WireGuard, privateKey, presharedKey, endpoint string, allowed []netip.Prefix) string {
	var config strings.Builder
	config.WriteString("[Interface]\n")
	config.WriteString("PrivateKey = ")
	config.WriteString(privateKey)
	config.WriteString("\n\n[Peer]\n")
	config.WriteString("PublicKey = ")
	config.WriteString(wg.PeerPublicKeyValue())
	config.WriteString("\n")
	if presharedKey != "" {
		config.WriteString("PresharedKey = ")
		config.WriteString(presharedKey)
		config.WriteString("\n")
	}
	config.WriteString("Endpoint = ")
	config.WriteString(endpoint)
	config.WriteString("\nAllowedIPs = ")
	parts := make([]string, 0, len(allowed))
	for _, prefix := range allowed {
		parts = append(parts, prefix.String())
	}
	config.WriteString(strings.Join(parts, ", "))
	if keepalive := wg.PersistentKeepaliveValue(); keepalive > 0 {
		config.WriteString("\nPersistentKeepalive = ")
		config.WriteString(strconv.Itoa(keepalive))
	}
	config.WriteString("\n")
	return config.String()
}

// ReadStatus reports the interface state, the newest handshake timestamp, and
// the configured peer/endpoint. It never invokes wg's dump command because
// that output includes the interface private key.
func (c *Controller) ReadStatus(wg config.WireGuard) Status {
	return c.ReadStatusContext(context.Background(), wg)
}

// ReadStatusContext is ReadStatus bounded by the caller's context.
func (c *Controller) ReadStatusContext(ctx context.Context, wg config.WireGuard) Status {
	if ctx == nil {
		ctx = context.Background()
	}
	status := Status{
		PeerPublicKey: wg.PeerPublicKeyValue(),
		Endpoint:      wg.EndpointValue(),
	}
	runner := c.runner()
	output, err := runner.Run(ctx, "ip", []string{"-o", "link", "show", "dev", c.linkName()}, nil)
	if err != nil {
		message := strings.TrimSpace(output)
		if message == "" {
			message = err.Error()
		}
		status.Error = sanitizeCommandError(message)
		return status
	}
	status.InterfaceUp = linkIsUp(output)
	if !status.InterfaceUp {
		status.Error = "WireGuard interface is not up"
		return status
	}
	output, err = runner.Run(ctx, "wg", []string{"show", c.linkName(), "latest-handshakes"}, nil)
	if err != nil {
		message := strings.TrimSpace(output)
		if message == "" {
			message = err.Error()
		}
		status.Error = sanitizeCommandError(message)
		return status
	}
	status.LastHandshake = latestHandshake(output)
	return status
}

func linkIsUp(output string) bool {
	start := strings.Index(output, "<")
	end := strings.Index(output, ">")
	if start < 0 || end <= start {
		return false
	}
	for _, flag := range strings.Split(output[start+1:end], ",") {
		if strings.TrimSpace(flag) == "UP" {
			return true
		}
	}
	return false
}

func latestHandshake(output string) *time.Time {
	var newest int64
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		seconds, err := strconv.ParseInt(fields[len(fields)-1], 10, 64)
		if err != nil || seconds <= 0 {
			continue
		}
		if seconds > newest {
			newest = seconds
		}
	}
	if newest <= 0 {
		return nil
	}
	timestamp := time.Unix(newest, 0).UTC()
	return &timestamp
}

func sanitizeCommandError(message string) string {
	if len(message) > 512 {
		message = message[:512]
	}
	if strings.Contains(strings.ToLower(message), "private") || strings.Contains(strings.ToLower(message), "preshared") {
		return "WireGuard command failed without exposing key material"
	}
	return message
}
