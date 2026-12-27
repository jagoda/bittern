package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"bittern.invalid/agent/internal/auth"
)

const (
	defaultConsoleAuthPath = "/var/lib/bittern/auth.json"
	defaultConsoleAttempts = 3
	maxConsoleAttempts     = 10
)

var errConsoleNoTTY = errors.New("console-login needs an interactive terminal")

// consoleLoginDeps separates the interactive shell exec and terminal I/O from
// the authentication policy so tests can exercise success, failure,
// unconfigured state and retry/backoff without a real root shell or VT.
type consoleLoginDeps struct {
	euid         func() int
	readPassword func(prompt string, out io.Writer) (string, error)
	sleep        func(time.Duration)
	shell        func() error
	out          io.Writer
}

func defaultConsoleLoginDeps() consoleLoginDeps {
	return consoleLoginDeps{
		euid:         os.Geteuid,
		readPassword: readPasswordFromTTY,
		sleep:        time.Sleep,
		shell:        startConsoleShell,
		out:          os.Stdout,
	}
}

func runConsoleLogin(args []string) error {
	return runConsoleLoginWith(args, defaultConsoleLoginDeps())
}

func runConsoleLoginWith(args []string, deps consoleLoginDeps) error {
	flags := flag.NewFlagSet("console-login", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	authState := flags.String("auth-state", defaultConsoleAuthPath, "authentication state file for the administrator password")
	attempts := flags.Int("attempts", defaultConsoleAttempts, "maximum password attempts before locking this login")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *attempts < 1 || *attempts > maxConsoleAttempts {
		return fmt.Errorf("--attempts must be between 1 and %d", maxConsoleAttempts)
	}
	if deps.euid == nil {
		deps.euid = os.Geteuid
	}
	if deps.readPassword == nil {
		deps.readPassword = readPasswordFromTTY
	}
	if deps.sleep == nil {
		deps.sleep = time.Sleep
	}
	if deps.shell == nil {
		deps.shell = startConsoleShell
	}
	if deps.out == nil {
		deps.out = os.Stdout
	}
	// Only the root-owned tty2 unit may invoke this helper. Refusing any
	// other effective uid keeps it from becoming an unprivileged or kiosk
	// user's password-to-root path.
	if deps.euid() != 0 {
		return errors.New("console-login must run as root")
	}

	configured, err := auth.PasswordConfigured(*authState)
	if err != nil {
		return fmt.Errorf("console-login cannot read the authentication state: %w", err)
	}
	if !configured {
		return errors.New("administrator password is not configured; finish first-run setup first")
	}
	store, err := auth.Open(auth.Options{
		StatePath: *authState,
		RateLimit: auth.RateLimitPolicy{
			PerAddress: *attempts,
			Global:     *attempts,
			Window:     10 * time.Minute,
			Lockout:    5 * time.Minute,
		},
	})
	if err != nil {
		return fmt.Errorf("console-login cannot open the authentication state: %w", err)
	}

	fmt.Fprintln(deps.out, "Bittern admin terminal. Press Ctrl+Alt+F1 or run chvt 1 to return to the kiosk.")
	for attempt := 1; attempt <= *attempts; attempt++ {
		password, readErr := deps.readPassword("Bittern administrator password: ", deps.out)
		if readErr != nil {
			return readErr
		}
		_, loginErr := store.Login(auth.AdministratorUsername, password, "console")
		switch {
		case loginErr == nil:
			password = ""
			return deps.shell()
		case errors.Is(loginErr, auth.ErrRateLimited):
			return errors.New("console login is locked after too many failed attempts")
		case errors.Is(loginErr, auth.ErrInvalidCredentials):
			fmt.Fprintln(deps.out, "Incorrect password.")
			if attempt == *attempts {
				return errors.New("console login locked after too many failed attempts")
			}
			delay := time.Duration(attempt) * time.Second
			if delay > 5*time.Second {
				delay = 5 * time.Second
			}
			fmt.Fprintf(deps.out, "Try again in %s.\n", delay)
			deps.sleep(delay)
		default:
			return fmt.Errorf("console-login failed: %w", loginErr)
		}
	}
	return errors.New("console login locked after too many failed attempts")
}

// readPasswordFromTTY prompts on the attached terminal and reads one line with
// terminal echo disabled. The password is never written or logged.
func readPasswordFromTTY(prompt string, out io.Writer) (string, error) {
	if out == nil {
		out = os.Stdout
	}
	fd := int(os.Stdin.Fd())
	var term syscall.Termios
	if _, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, uintptr(fd), uintptr(syscall.TCGETS), uintptr(unsafe.Pointer(&term)), 0, 0, 0); errno != 0 {
		return "", errConsoleNoTTY
	}
	original := term
	term.Lflag &^= syscall.ECHO
	if _, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, uintptr(fd), uintptr(syscall.TCSETS), uintptr(unsafe.Pointer(&term)), 0, 0, 0); errno != 0 {
		return "", fmt.Errorf("console-login could not disable terminal echo")
	}
	defer func() {
		_, _, _ = syscall.Syscall6(syscall.SYS_IOCTL, uintptr(fd), uintptr(syscall.TCSETS), uintptr(unsafe.Pointer(&original)), 0, 0, 0)
		fmt.Fprintln(out)
	}()
	if prompt != "" {
		fmt.Fprint(out, prompt)
	}
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		if errors.Is(err, io.EOF) {
			return "", errors.New("no password was entered")
		}
		return "", fmt.Errorf("read password: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// startConsoleShell starts an interactive root shell on the current TTY.
func startConsoleShell() error {
	shell := "/bin/bash"
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}
	command := exec.Command(shell, "-i")
	command.Stdin = os.Stdin
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	command.Env = os.Environ()
	return command.Run()
}
