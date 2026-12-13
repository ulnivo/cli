package app

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/ulnivo/cli/internal/config"
	"github.com/ulnivo/sdk-go"
)

const (
	envServer = "ULNIVO_BASE_URL"
	envToken  = "ULNIVO_TOKEN"
	envDrive  = "ULNIVO_DRIVE"

	openTimeout = 60 * time.Second
)

// credentials are the server and token a command works with.
type credentials struct {
	server, token string
	tokenFrom     string
	// drive is the organization (or personal) drive to work in; empty lets the token decide.
	drive string
}

// resolve takes the server and token from the environment first, then from the saved config.
func (a *app) resolve() (credentials, error) {
	dir, err := config.Dir(a.getenv)
	if err != nil {
		return credentials{}, err
	}
	saved, err := config.Load(dir)
	if err != nil {
		return credentials{}, err
	}
	c := credentials{server: saved.Server, token: saved.Token, drive: saved.Drive}
	if c.token != "" {
		c.tokenFrom = "config file " + config.Path(dir)
	}
	if v := a.getenv(envServer); v != "" {
		c.server = v
	}
	if v := a.getenv(envDrive); v != "" {
		c.drive = v
	}
	if v := a.getenv(envToken); v != "" {
		c.token, c.tokenFrom = v, "environment variable "+envToken
	}
	return c, nil
}

// require checks that both values are present and the server address is usable.
func (c credentials) require() error {
	if c.server == "" {
		return errors.New("no server address: run \"ulnivo login --server <address>\" or set " + envServer)
	}
	if c.token == "" {
		return errors.New("no API token: run \"ulnivo login\" or set " + envToken)
	}
	return validateServer(c.server)
}

// validateServer accepts https addresses, and http only for this computer.
func validateServer(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("server address %q must look like https://host", raw)
	}
	if u.Scheme == "http" {
		switch u.Hostname() {
		case "localhost", "127.0.0.1", "::1":
		default:
			return fmt.Errorf("server address %q uses plain http; use https so the token is not sent in the clear", raw)
		}
	}
	return nil
}

// connect signs in to the server with the resolved credentials.
func (a *app) connect(ctx context.Context) (Engine, error) {
	c, err := a.resolve()
	if err != nil {
		return nil, err
	}
	if err := c.require(); err != nil {
		return nil, err
	}
	return a.signIn(ctx, c.server, c.token, c.drive)
}

func (a *app) signIn(ctx context.Context, server, token, drive string) (Engine, error) {
	open := a.Open
	if open == nil {
		open = DefaultOpen
	}
	ctx, cancel := context.WithTimeout(ctx, openTimeout)
	defer cancel()
	eng, err := open(ctx, ulnivo.Config{BaseURL: server, Token: token, DriveID: drive, UserAgent: "ulnivo-cli/" + a.Version})
	if err != nil {
		return nil, fmt.Errorf("signing in: %w", a.scrub(err, token))
	}
	return eng, nil
}

// scrub removes the token from an error so it can never be printed.
func (a *app) scrub(err error, token string) error {
	if token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "***"))
}
