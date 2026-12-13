// Command ulnivo is the command-line tool for Ulnivo: with an API token it lists, uploads and downloads files.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/ulnivo/cli/internal/app"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := app.Run(ctx, os.Args[1:], app.Deps{
		Stdin:            os.Stdin,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		Getenv:           os.Getenv,
		Open:             app.DefaultOpen,
		ListDrives:       app.DefaultListDrives,
		StderrIsTerminal: isTerminal(os.Stderr),
		Version:          version,
	})
	stop()
	os.Exit(code)
}

// isTerminal reports whether f is an interactive console.
func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
