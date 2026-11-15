package apply

import (
	"context"
	"crypto/tls"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ExecSystem is the production System implementation. It is the only place
// that runs systemctl, nft, dnsmasq, chronyd or docker.
type ExecSystem struct {
	// Offline skips unit management and is used only by the CLI's explicit
	// offline provisioning mode. Native checks still run when installed.
	Offline bool
	// CheckTimeout bounds each native checker. Zero means 30 seconds.
	CheckTimeout time.Duration
	// HTTPClient is used by HTTP health probes. Nil uses a short-timeout
	// client that accepts the appliance's self-signed certificate.
	HTTPClient *http.Client
}

// NewExecSystem returns the production system implementation.
func NewExecSystem() *ExecSystem {
	return &ExecSystem{}
}

func (s *ExecSystem) WriteFile(path string, data []byte, mode fs.FileMode) error {
	return writeFileAtomic(path, data, mode)
}

func (s *ExecSystem) RemoveFile(path string) error {
	err := os.Remove(path)
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	return err
}

func (s *ExecSystem) StartUnit(unit string) error {
	if s.Offline {
		return nil
	}
	return s.unitCommand("start", unit)
}

func (s *ExecSystem) RestartUnit(unit string) error {
	if s.Offline {
		return nil
	}
	return s.unitCommand("restart", unit)
}

func (s *ExecSystem) StopUnit(unit string) error {
	if s.Offline {
		return nil
	}
	return s.unitCommand("stop", unit)
}

func (s *ExecSystem) DaemonReload() error {
	if s.Offline {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout())
	defer cancel()
	output, err := exec.CommandContext(ctx, "systemctl", "daemon-reload").CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("systemctl daemon-reload: %s", message)
	}
	return nil
}

func (s *ExecSystem) UdevReload() error {
	if s.Offline {
		return nil
	}
	output, err := s.command("udevadm", "control", "--reload")
	if err != nil {
		message := strings.TrimSpace(output)
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("udevadm control --reload: %s", message)
	}
	return nil
}

func (s *ExecSystem) UdevTriggerNetwork() error {
	if s.Offline {
		return nil
	}
	output, err := s.command("udevadm", "trigger", "--action=add", "--subsystem-match=net")
	if err != nil {
		message := strings.TrimSpace(output)
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("udevadm trigger --action=add --subsystem-match=net: %s", message)
	}
	return nil
}

func (s *ExecSystem) WaitForInterfaces(names []string, timeout time.Duration) error {
	if s.Offline || len(names) == 0 {
		return nil
	}
	if timeout <= 0 {
		timeout = udevWaitTimeout
	}
	deadline := time.Now().Add(timeout)
	for {
		var missing []string
		for _, name := range names {
			if _, err := net.InterfaceByName(name); err != nil {
				missing = append(missing, name)
			}
		}
		if len(missing) == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("interfaces did not appear within %s: %s", timeout, strings.Join(missing, ", "))
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (s *ExecSystem) unitCommand(action, unit string) error {
	timeout := s.timeout()
	if unit == "bittern-frigate.service" {
		// The unit pulls the pinned image and runs docker compose up. A cold
		// first start can take several minutes; the unit's own TimeoutStartSec
		// is 600s.
		timeout = 15 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, "systemctl", action, unit).CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		return fmt.Errorf("systemctl %s %s: %s", action, unit, message)
	}
	return nil
}

func (s *ExecSystem) timeout() time.Duration {
	if s.CheckTimeout > 0 {
		return s.CheckTimeout
	}
	return 30 * time.Second
}

// chronyCheckFile returns a path the Debian chronyd AppArmor profile can read.
// The profile allows /etc/chrony but not the apply staging tree, so the check
// runs against a temporary copy in that directory and removes it afterwards.
func chronyCheckFile(staged string) (string, func(), error) {
	directory := "/etc/chrony"
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		return staged, func() {}, nil
	}
	data, err := os.ReadFile(staged)
	if err != nil {
		return "", func() {}, fmt.Errorf("read staged chrony config: %w", err)
	}
	temp, err := os.CreateTemp(directory, ".bittern-check-*.conf")
	if err != nil {
		return "", func() {}, fmt.Errorf("create chrony check file: %w", err)
	}
	name := temp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("mode chrony check file: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		cleanup()
		return "", func() {}, fmt.Errorf("write chrony check file: %w", err)
	}
	if err := temp.Close(); err != nil {
		cleanup()
		return "", func() {}, fmt.Errorf("close chrony check file: %w", err)
	}
	return name, cleanup, nil
}

func (s *ExecSystem) RunCheck(check Check) CheckResult {
	result := CheckResult{Name: check.Name, Kind: check.Kind}
	if check.Name == "" {
		result.Name = check.Kind
	}
	switch check.Kind {
	case CheckNft:
		nft := findExecutable("nft", "/usr/sbin/nft", "/sbin/nft", "/usr/local/sbin/nft")
		if nft == "" {
			result.Status = CheckSkipped
			result.Reason = "nft is not installed"
			return result
		}
		output, err := s.command(nft, "-c", "-f", check.Path)
		if err == nil {
			result.Status = CheckPassed
			return result
		}
		if nftEnvironmentFailure(output) {
			result.Status = CheckSkipped
			result.Reason = "nft -c could not initialise netlink in this environment; ruleset not validated: " +
				strings.TrimSpace(output)
			return result
		}
		result.Status = CheckFailed
		result.Reason = strings.TrimSpace(output)
		if result.Reason == "" {
			result.Reason = err.Error()
		}
		return result
	case CheckDnsmasq:
		dnsmasq := findExecutable("dnsmasq", "/usr/sbin/dnsmasq", "/sbin/dnsmasq")
		if dnsmasq == "" {
			result.Status = CheckSkipped
			result.Reason = "dnsmasq is not installed"
			return result
		}
		output, err := s.command(dnsmasq, "--test", "--conf-file="+check.Path)
		if err != nil {
			result.Status = CheckFailed
			result.Reason = strings.TrimSpace(output)
			if result.Reason == "" {
				result.Reason = err.Error()
			}
			return result
		}
		if !strings.Contains(output, "syntax check OK") {
			result.Status = CheckFailed
			result.Reason = "dnsmasq --test did not report a syntax check: " + strings.TrimSpace(output)
			return result
		}
		result.Status = CheckPassed
		return result
	case CheckChrony:
		chronyd := findExecutable("chronyd", "/usr/sbin/chronyd", "/sbin/chronyd")
		if chronyd == "" {
			result.Status = CheckSkipped
			result.Reason = "chronyd is not installed"
			return result
		}
		checkPath, cleanup, err := chronyCheckFile(check.Path)
		if err != nil {
			result.Status = CheckFailed
			result.Reason = err.Error()
			return result
		}
		defer cleanup()
		output, err := s.command(chronyd, "-p", "-f", checkPath)
		if err != nil {
			result.Status = CheckFailed
			result.Reason = strings.TrimSpace(output)
			if result.Reason == "" {
				result.Reason = err.Error()
			}
			return result
		}
		result.Status = CheckPassed
		return result
	case CheckFrigate:
		if check.Image == "" {
			result.Status = CheckSkipped
			result.Reason = "no pinned Frigate image supplied for the config check"
			return result
		}
		docker := findExecutable("docker", "/usr/bin/docker", "/usr/local/bin/docker")
		if docker == "" {
			result.Status = CheckSkipped
			result.Reason = "docker is not installed"
			return result
		}
		check.EnvFile = strings.TrimSpace(check.EnvFile)
		if check.EnvFile != "" {
			if _, err := os.Stat(check.EnvFile); err != nil {
				result.Status = CheckFailed
				result.Reason = "camera env file is not available for the config check: " + err.Error()
				result.Command = frigateCheckCommand(check)
				return result
			}
		}
		args := frigateCheckArgs(check)
		result.Command = frigateCheckCommand(check)
		output, err := s.commandWithTimeout(15*time.Minute, docker, args...)
		if err != nil {
			result.Status = CheckFailed
			result.Reason = strings.TrimSpace(output)
			if result.Reason == "" {
				result.Reason = err.Error()
			}
			return result
		}
		result.Status = CheckPassed
		return result
	default:
		result.Status = CheckSkipped
		result.Reason = "no native checker for kind " + check.Kind
		return result
	}
}

// frigateCheckArgs is the upstream validate-config invocation with the
// generated camera env file when one is required for substitution.
func frigateCheckArgs(check Check) []string {
	configPath := check.Path
	if filepath.Ext(configPath) != "" {
		configPath = filepath.Dir(configPath)
	}
	args := []string{"run", "--rm", "--network", "none", "--platform", "linux/amd64"}
	if check.EnvFile != "" {
		args = append(args, "--env-file", check.EnvFile)
	}
	args = append(args,
		"-v", configPath+":/config:ro",
		"--entrypoint", "python3",
		check.Image,
		"-u", "-m", "frigate", "--validate-config",
	)
	return args
}

func frigateCheckCommand(check Check) string {
	parts := []string{"docker"}
	for _, arg := range frigateCheckArgs(check) {
		if strings.ContainsAny(arg, " \t\n\"'") {
			arg = fmt.Sprintf("%q", arg)
		}
		parts = append(parts, arg)
	}
	return strings.Join(parts, " ")
}

func (s *ExecSystem) ProbeHealth(probe Probe) ProbeResult {
	result := ProbeResult{Name: probe.Name, Kind: probe.Kind}
	if result.Name == "" {
		result.Name = probe.Kind
	}
	switch probe.Kind {
	case ProbeOffline:
		result.Status = ProbeSkipped
		result.Reason = "offline provisioning mode: units and network were not exercised"
		return result
	case ProbeUnit:
		if !s.Offline {
			output, err := s.command("systemctl", "is-active", "--quiet", probe.Target)
			if err != nil {
				result.Status = ProbeFailed
				result.Reason = "unit is not active: " + strings.TrimSpace(output)
				if result.Reason == "unit is not active: " {
					result.Reason = err.Error()
				}
				return result
			}
		}
		result.Status = ProbePassed
		return result
	case ProbeLink:
		iface, err := net.InterfaceByName(probe.Target)
		if err != nil {
			result.Status = ProbeFailed
			result.Reason = err.Error()
			return result
		}
		if iface.Flags&net.FlagUp == 0 {
			result.Status = ProbeFailed
			result.Reason = "interface is down"
			return result
		}
		result.Status = ProbePassed
		return result
	case ProbeAddress:
		iface, err := net.InterfaceByName(probe.Target)
		if err != nil {
			result.Status = ProbeFailed
			result.Reason = err.Error()
			return result
		}
		addresses, err := iface.Addrs()
		if err != nil {
			result.Status = ProbeFailed
			result.Reason = err.Error()
			return result
		}
		for _, address := range addresses {
			if strings.Contains(address.String(), ".") {
				result.Status = ProbePassed
				return result
			}
		}
		result.Status = ProbeFailed
		result.Reason = "interface has no IPv4 address"
		return result
	case ProbeNftTable:
		nft := findExecutable("nft", "/usr/sbin/nft", "/sbin/nft", "/usr/local/sbin/nft")
		if nft == "" {
			result.Status = ProbeFailed
			result.Reason = "nft is not installed; the firewall health gate cannot run"
			return result
		}
		output, err := s.command(nft, "list", "table", "inet", "bittern")
		if err != nil {
			if nftEnvironmentFailure(output) {
				result.Status = ProbeSkipped
				result.Reason = "nft could not initialise netlink in this environment: " + strings.TrimSpace(output)
				return result
			}
			result.Status = ProbeFailed
			result.Reason = strings.TrimSpace(output)
			if result.Reason == "" {
				result.Reason = err.Error()
			}
			return result
		}
		result.Status = ProbePassed
		return result
	case ProbeHTTP:
		client := s.HTTPClient
		if client == nil {
			client = &http.Client{
				Timeout: 2 * time.Second,
				Transport: &http.Transport{
					// The appliance serves a self-signed certificate. TLS is
					// still the transport; the fingerprint is verified out of
					// band by the owner.
					TLSClientConfig: insecureTLSConfig(),
				},
			}
		}
		// docker compose up returns before the container's application is
		// ready. Poll for a bounded time so a slow first start is not an
		// immediate rollback, while a genuinely broken service still fails.
		deadline := time.Now().Add(5 * time.Minute)
		lastReason := "no response"
		for {
			request, err := http.NewRequest(http.MethodGet, probe.Target, nil)
			if err != nil {
				result.Status = ProbeFailed
				result.Reason = err.Error()
				return result
			}
			response, err := client.Do(request)
			if err == nil {
				_ = response.Body.Close()
				if response.StatusCode >= 200 && response.StatusCode < 400 {
					result.Status = ProbePassed
					return result
				}
				lastReason = fmt.Sprintf("HTTP %d", response.StatusCode)
			} else {
				lastReason = err.Error()
			}
			if time.Now().After(deadline) {
				result.Status = ProbeFailed
				result.Reason = lastReason
				return result
			}
			time.Sleep(2 * time.Second)
		}
	default:
		result.Status = ProbeSkipped
		result.Reason = "no health probe for kind " + probe.Kind
		return result
	}
}

func (s *ExecSystem) command(name string, args ...string) (string, error) {
	return s.commandWithTimeout(s.timeout(), name, args...)
}

func (s *ExecSystem) commandWithTimeout(timeout time.Duration, name string, args ...string) (string, error) {
	if timeout <= 0 {
		timeout = s.timeout()
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	return string(output), err
}

func insecureTLSConfig() *tls.Config {
	return &tls.Config{InsecureSkipVerify: true} // #nosec G402 -- self-signed appliance certificate, fingerprint checked by the owner.
}

func findExecutable(name string, candidates ...string) string {
	if path, err := exec.LookPath(name); err == nil {
		return path
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// nftEnvironmentFailure reports whether every non-empty output line is the
// netlink permission failure. A syntax error still appears alongside that
// failure, so it must not be mistaken for the environment skip.
func nftEnvironmentFailure(output string) bool {
	sawEnvironmentLine := false
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		switch {
		case strings.HasPrefix(trimmed, "netlink:"),
			strings.Contains(trimmed, "cache initialization failed"),
			strings.Contains(trimmed, "Operation not permitted"):
			sawEnvironmentLine = true
		default:
			return false
		}
	}
	return sawEnvironmentLine
}
