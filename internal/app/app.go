// Package app is the command layer of the ulnivo CLI: it parses commands and prints results. All
// cryptography, chunking and retries stay in the SDK.
package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/ulnivo/sdk-go"
)

// Engine is the part of the SDK the commands use.
type Engine interface {
	Limits(ctx context.Context) (ulnivo.Limits, error)
	ListFiles(ctx context.Context, opts ulnivo.ListOptions) ([]ulnivo.File, error)
	ListFolders(ctx context.Context, opts ulnivo.ListFoldersOptions) ([]ulnivo.Folder, error)
	ResolveFolder(ctx context.Context, names []string, opts ulnivo.FolderPathOptions) (ulnivo.FolderPath, error)
	Upload(ctx context.Context, src io.ReaderAt, size int64, opts ulnivo.UploadOptions) (ulnivo.File, error)
	DownloadToFolder(ctx context.Context, fileID, dir string, opts ulnivo.FolderDownloadOptions) (string, ulnivo.File, error)
	// Drive is the drive the engine works in.
	Drive() ulnivo.Drive
	Close()
}

// Deps are the outside world of the commands; tests replace them.
type Deps struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Getenv func(string) string
	// Open signs in to the server with a token.
	Open func(ctx context.Context, cfg ulnivo.Config) (Engine, error)
	// ListDrives asks which drives a token can work in; nil uses the SDK.
	ListDrives func(ctx context.Context, cfg ulnivo.Config) ([]ulnivo.Drive, error)
	// StderrIsTerminal says whether progress may redraw one line.
	StderrIsTerminal bool
	Version          string
}

// DefaultOpen opens the real SDK engine.
func DefaultOpen(ctx context.Context, cfg ulnivo.Config) (Engine, error) {
	return ulnivo.Open(ctx, cfg)
}

// DefaultListDrives asks the real server which drives a token can work in.
func DefaultListDrives(ctx context.Context, cfg ulnivo.Config) ([]ulnivo.Drive, error) {
	return ulnivo.ListDrives(ctx, cfg)
}

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

type command struct {
	name    string
	aliases []string
	summary string
	run     func(a *app, ctx context.Context, args []string) error
}

type app struct {
	Deps
	commands []command
}

// Run runs one command line (without the program name) and returns the exit code.
func Run(ctx context.Context, args []string, d Deps) int {
	a := &app{Deps: d}
	a.commands = []command{
		{"login", nil, "save the server address and API token", (*app).login},
		{"logout", nil, "forget the saved token", (*app).logout},
		{"config", nil, "show where the settings come from (never the token)", (*app).showConfig},
		{"drives", nil, "list the drives this token can work in", (*app).drives},
		{"limits", nil, "show what the server currently allows this token", (*app).limits},
		{"ls", []string{"list"}, "list files with their decrypted names", (*app).ls},
		{"folders", nil, "list folders with their decrypted names", (*app).folders},
		{"upload", []string{"put"}, "encrypt and upload a file", (*app).upload},
		{"get", []string{"download"}, "download a file, or every file of a folder, with resume", (*app).get},
	}
	if len(args) == 0 {
		a.usage(a.Stderr)
		return exitUsage
	}
	switch args[0] {
	case "help", "-h", "--help":
		a.usage(a.Stdout)
		return exitOK
	case "version", "--version":
		fmt.Fprintln(a.Stdout, "ulnivo", a.Version)
		return exitOK
	}
	cmd := a.find(args[0])
	if cmd == nil {
		fmt.Fprintf(a.Stderr, "ulnivo: unknown command %q\n\n", args[0])
		a.usage(a.Stderr)
		return exitUsage
	}
	err := cmd.run(a, ctx, args[1:])
	switch {
	case err == nil:
		return exitOK
	case errors.Is(err, flag.ErrHelp):
		return exitOK
	case errors.As(err, new(usageError)):
		fmt.Fprintln(a.Stderr, "ulnivo:", err)
		return exitUsage
	default:
		fmt.Fprintln(a.Stderr, "ulnivo:", a.describe(err))
		return exitError
	}
}

func (a *app) find(name string) *command {
	for i := range a.commands {
		c := &a.commands[i]
		if c.name == name {
			return c
		}
		for _, alias := range c.aliases {
			if alias == name {
				return c
			}
		}
	}
	return nil
}

func (a *app) usage(w io.Writer) {
	var b strings.Builder
	b.WriteString("Usage: ulnivo <command> [options]\n\nCommands:\n")
	for _, c := range a.commands {
		fmt.Fprintf(&b, "  %-8s %s\n", c.name, c.summary)
	}
	b.WriteString("\nEnvironment:\n")
	b.WriteString("  ULNIVO_BASE_URL  server address (overrides the saved one)\n")
	b.WriteString("  ULNIVO_TOKEN     API token (overrides the saved one)\n")
	b.WriteString("  ULNIVO_DRIVE     drive to work in, by name or id (overrides the saved one)\n")
	b.WriteString("\nRun \"ulnivo <command> -h\" for the options of a command.\n")
	fmt.Fprint(w, b.String())
}

// usageError is a mistake in how the command was typed.
type usageError string

func (e usageError) Error() string { return string(e) }

func usagef(format string, args ...any) error { return usageError(fmt.Sprintf(format, args...)) }

// newFlags makes a flag set that prints its help to stderr and returns errors instead of exiting.
func (a *app) newFlags(name, usage string) *flag.FlagSet {
	fs := flag.NewFlagSet("ulnivo "+name, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	fs.Usage = func() {
		fmt.Fprintf(a.Stderr, "Usage: ulnivo %s %s\n\nOptions:\n", name, usage)
		fs.PrintDefaults()
	}
	return fs
}

// parseFlags parses args where options may come before or after the positional values.
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		if args[0] == "--" {
			return append(positional, args[1:]...), nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func (a *app) getenv(key string) string {
	if a.Getenv == nil {
		return os.Getenv(key)
	}
	return a.Getenv(key)
}
