package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ulnivo/cli/internal/config"
)

// login checks the token against the server, then saves the server address and token.
func (a *app) login(ctx context.Context, args []string) error {
	fs := a.newFlags("login", "[--server <address>] [--token-stdin]")
	server := fs.String("server", "", "server address, for example https://ulnivo.example")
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
	token, err := a.loginToken(*fromStdin)
	if err != nil {
		return err
	}
	eng, err := a.signIn(ctx, addr, token)
	if err != nil {
		return err
	}
	eng.Close()
	if err := config.Save(dir, config.Settings{Server: addr, Token: token}); err != nil {
		return a.scrub(err, token)
	}
	fmt.Fprintf(a.Stdout, "Signed in to %s.\nSettings saved to %s (the token is not shown).\n", addr, config.Path(dir))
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
