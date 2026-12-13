package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/ulnivo/cli/internal/config"
	"github.com/ulnivo/sdk-go"
)

// login checks the token against the server, then saves the server address and token.
func (a *app) login(ctx context.Context, args []string) error {
	fs := a.newFlags("login", "[--server <address>] [--drive <id>] [--token-stdin]")
	server := fs.String("server", "", "server address, for example https://ulnivo.example")
	driveFlag := fs.String("drive", "", "drive to work in, by name or id (see \"ulnivo drives\"); needed only when the token can work in several drives")
	fromStdin := fs.Bool("token-stdin", false, "read the token from standard input instead of "+envToken)
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usagef("login takes no arguments, got %q", rest[0])
	}
	dir, err := config.Dir(a.getenv)
	if err != nil {
		return err
	}
	saved, err := config.Load(dir)
	if err != nil {
		return err
	}
	addr := firstNonEmpty(*server, a.getenv(envServer), saved.Server)
	if addr == "" {
		return usagef("give the server address: ulnivo login --server https://your-server")
	}
	if err := validateServer(addr); err != nil {
		return err
	}
	drive := firstNonEmpty(*driveFlag, a.getenv(envDrive), saved.Drive)
	token, err := a.loginToken(*fromStdin)
	if err != nil {
		return err
	}
	eng, err := a.signIn(ctx, addr, token, drive)
	if err != nil {
		if errors.Is(err, ulnivo.ErrDriveRequired) {
			a.showDriveChoices(ctx, addr, token)
		}
		return err
	}
	chosen := eng.Drive()
	eng.Close()
	// What is saved is the drive's id, so a rename of the organization cannot break the saved login. Nothing is
	// saved when no drive was asked for: the token then decides.
	savedDrive := ""
	if drive != "" {
		savedDrive = chosen.ID
	}
	if err := config.Save(dir, config.Settings{Server: addr, Token: token, Drive: savedDrive}); err != nil {
		return a.scrub(err, token)
	}
	fmt.Fprintf(a.Stdout, "Signed in to %s.\nDrive: %s (%s)\nSettings saved to %s (the token is not shown).\n", addr, chosen.Name, chosen.ID, config.Path(dir))
	return nil
}

// loginToken reads the token from stdin or from the environment; it is never taken from an argument.
func (a *app) loginToken(fromStdin bool) (string, error) {
	var token string
	if fromStdin {
		line, err := bufio.NewReader(a.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return "", errors.New("no token on standard input")
		}
		token = strings.TrimSpace(line)
	} else {
		token = strings.TrimSpace(a.getenv(envToken))
	}
	if token == "" {
		return "", usagef("give the token without typing it into the command line:\n" +
			"  PowerShell:  $env:ULNIVO_TOKEN = Read-Host \"token\"; ulnivo login\n" +
			"  or:          <something that prints the token> | ulnivo login --token-stdin")
	}
	return token, nil
}

// logout deletes the saved settings.
func (a *app) logout(ctx context.Context, args []string) error {
	fs := a.newFlags("logout", "")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	dir, err := config.Dir(a.getenv)
	if err != nil {
		return err
	}
	if err := config.Remove(dir); err != nil {
		return err
	}
	fmt.Fprintln(a.Stdout, "Saved settings removed.")
	if a.getenv(envToken) != "" {
		fmt.Fprintf(a.Stdout, "Note: %s is still set in this environment.\n", envToken)
	}
	return nil
}

// showConfig prints where the settings come from; the token itself is never printed.
func (a *app) showConfig(ctx context.Context, args []string) error {
	fs := a.newFlags("config", "")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	dir, err := config.Dir(a.getenv)
	if err != nil {
		return err
	}
	c, err := a.resolve()
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "config file: %s\n", config.Path(dir))
	fmt.Fprintf(a.Stdout, "server:      %s\n", orNone(c.server))
	fmt.Fprintf(a.Stdout, "drive:       %s\n", orDefaultDrive(c.drive))
	if c.token == "" {
		fmt.Fprintln(a.Stdout, "token:       not set")
	} else {
		fmt.Fprintf(a.Stdout, "token:       set (from %s)\n", c.tokenFrom)
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func orNone(s string) string {
	if s == "" {
		return "not set"
	}
	return s
}

// orDefaultDrive says which drive is used when none is set.
func orDefaultDrive(drive string) string {
	if drive == "" {
		return "not set (the token's own drive)"
	}
	return drive
}

// listDrives asks which drives a token can work in.
func (a *app) listDrives(ctx context.Context, server, token string) ([]ulnivo.Drive, error) {
	list := a.ListDrives
	if list == nil {
		list = DefaultListDrives
	}
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	drives, err := list(ctx, ulnivo.Config{BaseURL: server, Token: token, UserAgent: "ulnivo-cli/" + a.Version})
	if err != nil {
		return nil, a.scrub(err, token)
	}
	return drives, nil
}

// showDriveChoices tells a person whose token can work in several drives which ones, so they never need an id.
func (a *app) showDriveChoices(ctx context.Context, server, token string) {
	drives, err := a.listDrives(ctx, server, token)
	if err != nil {
		return
	}
	fmt.Fprintln(a.Stderr, "This token can work in several drives:")
	a.printDrives(a.Stderr, drives, "")
	fmt.Fprintln(a.Stderr, "Choose one with: ulnivo login --drive \"<name>\"")
}

// printDrives prints one drive per line; the drive in use, if any, is marked with *.
func (a *app) printDrives(w io.Writer, drives []ulnivo.Drive, inUse string) {
	for _, drive := range drives {
		mark := " "
		if drive.ID == inUse {
			mark = "*"
		}
		kind := "personal"
		if drive.Organization {
			kind = "organization"
		}
		fmt.Fprintf(w, "%s %-24s %-13s %s\n", mark, drive.Name, kind, drive.ID)
	}
}

// drives lists the drives the saved token can work in, by name, with their ids.
func (a *app) drives(ctx context.Context, args []string) error {
	fs := a.newFlags("drives", "")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	c, err := a.resolve()
	if err != nil {
		return err
	}
	if err := c.require(); err != nil {
		return err
	}
	drives, err := a.listDrives(ctx, c.server, c.token)
	if err != nil {
		return fmt.Errorf("listing drives: %w", err)
	}
	if len(drives) == 0 {
		return ulnivo.ErrNoDrive
	}
	inUse := ""
	for _, drive := range drives {
		if strings.EqualFold(drive.ID, c.drive) || strings.EqualFold(drive.Name, c.drive) {
			inUse = drive.ID
		}
	}
	if c.drive == "" && len(drives) == 1 {
		inUse = drives[0].ID
	}
	a.printDrives(a.Stdout, drives, inUse)
	if inUse == "" {
		fmt.Fprintln(a.Stdout, "\nNo drive is chosen yet. Choose one with: ulnivo login --drive \"<name>\"")
	}
	return nil
}
