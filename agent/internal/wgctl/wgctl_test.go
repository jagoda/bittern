package wgctl

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/secrets"
)

const (
	privateKey = "AQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQEBAQE="
	peerKey    = "AgICAgICAgICAgICAgICAgICAgICAgICAgICAgICAgI="
	pskKey     = "AwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwMDAwM="
)

type command struct {
	name  string
	args  []string
	stdin string
}

type fakeRunner struct {
	commands   []command
	failOn     string
	failOutput string
	linkOut    string
	hsOut      string
}

func (f *fakeRunner) Run(_ context.Context, name string, args []string, stdin []byte) (string, error) {
	f.commands = append(f.commands, command{name: name, args: append([]string(nil), args...), stdin: string(stdin)})
	key := name + " " + strings.Join(args, " ")
	if f.failOn != "" && strings.Contains(key, f.failOn) {
		if f.failOutput != "" {
			return f.failOutput, errors.New("exit status 1")
		}
		return "simulated failure", errors.New("exit status 1")
	}
	switch {
	case name == "ip" && len(args) >= 2 && args[1] == "link" && len(args) >= 3 && args[2] == "show":
		if f.linkOut != "" {
			return f.linkOut, nil
		}
		return "2: wg0: <POINTOPOINT,NOARP,UP,LOWER_UP> mtu 1420 state UNKNOWN", nil
	case name == "wg" && len(args) >= 3 && args[2] == "latest-handshakes":
		if f.hsOut != "" {
			return f.hsOut, nil
		}
		return peerKey + "\t1700000000\n", nil
	}
	return "", nil
}

func enabledConfig() config.WireGuard {
	address := "10.8.0.2/32"
	peer := peerKey
	endpoint := "vpn.example.com:51820"
	keepalive := 25
	return config.WireGuard{
		Enabled:             true,
		Address:             &address,
		PeerPublicKey:       &peer,
		Endpoint:            &endpoint,
		AllowedIPs:          []string{"10.8.0.0/24", "192.168.50.0/24", "fd00:10::/64"},
		PersistentKeepalive: &keepalive,
		PresharedKey:        true,
	}
}

func enabledSecrets() secrets.Document {
	return secrets.Document{RemoteAccess: &secrets.RemoteAccess{WireGuard: secrets.WireGuardSecrets{
		PrivateKey:   privateKey,
		PresharedKey: pskKey,
	}}}
}

func TestUpUsesPolicyTableAndStdinWithoutKeysInArgs(t *testing.T) {
	runner := &fakeRunner{}
	controller := &Controller{Runner: runner}
	if err := controller.Up(enabledConfig(), enabledSecrets()); err != nil {
		t.Fatal(err)
	}
	var setconf *command
	for index := range runner.commands {
		cmd := &runner.commands[index]
		for _, arg := range cmd.args {
			if strings.Contains(arg, privateKey) || strings.Contains(arg, pskKey) || strings.Contains(arg, peerKey) {
				t.Fatalf("key material appeared in command arguments: %v", cmd.args)
			}
		}
		if cmd.name == "wg" && len(cmd.args) > 0 && cmd.args[0] == "setconf" {
			setconf = cmd
		}
	}
	if setconf == nil {
		t.Fatalf("wg setconf was not invoked: %+v", runner.commands)
	}
	if setconf.args[len(setconf.args)-1] != "/dev/stdin" {
		t.Fatalf("setconf did not read stdin: %v", setconf.args)
	}
	if !strings.Contains(setconf.stdin, privateKey) || !strings.Contains(setconf.stdin, pskKey) ||
		!strings.Contains(setconf.stdin, "Endpoint = vpn.example.com:51820") ||
		!strings.Contains(setconf.stdin, "PersistentKeepalive = 25") ||
		!strings.Contains(setconf.stdin, "AllowedIPs = 10.8.0.0/24, 192.168.50.0/24, fd00:10::/64") {
		t.Fatalf("setconf stdin = %q", setconf.stdin)
	}
	// Routes are only in the dedicated table; no main-table route or DNS file
	// is ever touched.
	sawV4Rule := false
	sawV4Route := false
	sawV6 := false
	for _, cmd := range runner.commands {
		joined := strings.Join(cmd.args, " ")
		if strings.Contains(joined, "rule add") && strings.Contains(joined, "from 10.8.0.2 lookup 51820") {
			sawV4Rule = true
		}
		if strings.Contains(joined, "route replace 10.8.0.0/24 dev wg0 table 51820") {
			sawV4Route = true
		}
		if strings.Contains(joined, "table 51820") && strings.Contains(joined, "-6") {
			sawV6 = true
		}
		if cmd.name == "ip" && strings.Contains(joined, "route replace") && !strings.Contains(joined, "table 51820") {
			t.Fatalf("route changed outside the policy table: %v", cmd.args)
		}
		if cmd.name == "ip" && strings.Contains(joined, "route replace 0.0.0.0/0") {
			t.Fatalf("default route was modified: %v", cmd.args)
		}
		if strings.Contains(cmd.args[0], "dns") || strings.Contains(joined, "resolv.conf") {
			t.Fatalf("DNS was modified: %v", cmd.args)
		}
	}
	if !sawV4Rule || !sawV4Route || !sawV6 {
		t.Fatalf("route isolation commands missing or unexpected: %+v", runner.commands)
	}
}

func TestUpFailureTearsDownPartialState(t *testing.T) {
	cases := []struct {
		name   string
		failOn string
	}{
		{"setconf", "wg setconf"},
		{"address", "ip address replace"},
		{"link up", "ip link set dev wg0 up"},
		{"route", "ip -4 route replace"},
		{"rule", "ip -4 rule add"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := &fakeRunner{failOn: testCase.failOn, failOutput: "failed with " + privateKey}
			controller := &Controller{Runner: runner}
			err := controller.Up(enabledConfig(), enabledSecrets())
			if err == nil {
				t.Fatal("up succeeded despite injected failure")
			}
			if strings.Contains(err.Error(), privateKey) || strings.Contains(err.Error(), pskKey) {
				t.Fatal("error leaked key material")
			}
			linkAdded := false
			sawFlush := false
			sawRuleDelete := false
			sawLinkDelete := false
			for _, cmd := range runner.commands {
				joined := strings.Join(cmd.args, " ")
				if strings.Contains(joined, "link add dev wg0 type wireguard") {
					linkAdded = true
				}
				if strings.Contains(joined, "route flush table 51820") {
					sawFlush = true
				}
				if strings.Contains(joined, "rule del pref 51820") {
					sawRuleDelete = true
				}
				if strings.Contains(joined, "link del dev wg0") {
					sawLinkDelete = true
				}
			}
			if !linkAdded {
				t.Fatalf("up did not reach link creation before failure: %+v", runner.commands)
			}
			if !sawFlush || !sawRuleDelete || !sawLinkDelete {
				t.Fatalf("failed up did not tear down rules, table and interface: %+v", runner.commands)
			}
		})
	}
}

func TestDownRemovesRulesRoutesAndInterfaceIdempotently(t *testing.T) {
	runner := &fakeRunner{}
	controller := &Controller{Runner: runner}
	if err := controller.Down(); err != nil {
		t.Fatal(err)
	}
	if err := controller.Down(); err != nil {
		t.Fatal(err)
	}
	var sawRule, sawFlush, sawLink bool
	for _, cmd := range runner.commands {
		joined := strings.Join(cmd.args, " ")
		if strings.Contains(joined, "rule del pref 51820") {
			sawRule = true
		}
		if strings.Contains(joined, "route flush table 51820") {
			sawFlush = true
		}
		if strings.Contains(joined, "link del dev wg0") {
			sawLink = true
		}
	}
	if !sawRule || !sawFlush || !sawLink {
		t.Fatalf("down commands incomplete: %+v", runner.commands)
	}
}

func TestReadStatusParsesLinkAndHandshakeWithoutDump(t *testing.T) {
	runner := &fakeRunner{
		linkOut: "2: wg0: <POINTOPOINT,NOARP,UP,LOWER_UP> mtu 1420 state UNKNOWN",
		hsOut:   peerKey + "\t1700000000\n" + peerKey + "\t1700000100\n",
	}
	controller := &Controller{Runner: runner}
	status := controller.ReadStatus(enabledConfig())
	if !status.InterfaceUp || status.Error != "" {
		t.Fatalf("status = %+v", status)
	}
	want := time.Unix(1700000100, 0).UTC()
	if status.LastHandshake == nil || !status.LastHandshake.Equal(want) {
		t.Fatalf("last handshake = %v, want %v", status.LastHandshake, want)
	}
	for _, cmd := range runner.commands {
		if cmd.name == "wg" && len(cmd.args) > 0 && cmd.args[len(cmd.args)-1] == "dump" {
			t.Fatal("status called wg dump, which prints the private key")
		}
	}
}

func TestUpRejectsMissingSecretAndRejectsDefaultRoute(t *testing.T) {
	controller := &Controller{Runner: &fakeRunner{}}
	cfg := enabledConfig()
	if err := controller.Up(cfg, secrets.Document{}); err == nil {
		t.Fatal("missing private key was accepted")
	}
	cfg.AllowedIPs = []string{"0.0.0.0/0"}
	if err := controller.Up(cfg, enabledSecrets()); err == nil {
		t.Fatal("default route allowed IP was accepted")
	}
}

func TestKeyStringsAreBase64(t *testing.T) {
	for _, key := range []string{privateKey, peerKey, pskKey} {
		if _, err := base64.StdEncoding.DecodeString(key); err != nil {
			t.Fatalf("test key invalid: %v", err)
		}
	}
}

func TestUpRedactsSecretFromCommandError(t *testing.T) {
	runner := &fakeRunner{failOn: "wg setconf"}
	// Return an error that echoes a key to prove the controller redacts it.
	runner.failOutput = "bad config " + privateKey + " " + pskKey
	controller := &Controller{Runner: runner}
	err := controller.Up(enabledConfig(), enabledSecrets())
	if err == nil {
		t.Fatal("up succeeded despite setconf failure")
	}
	if strings.Contains(err.Error(), privateKey) || strings.Contains(err.Error(), pskKey) {
		t.Fatal("command error leaked key material")
	}
}
