package app

import (
	"context"
	"fmt"
	"text/tabwriter"
	"time"

	"github.com/ulnivo/cli/internal/progress"
	"github.com/ulnivo/sdk-go"
)

// limits prints what the server currently allows this token.
func (a *app) limits(ctx context.Context, args []string) error {
	fs := a.newFlags("limits", "")
	if _, err := parseFlags(fs, args); err != nil {
		return err
	}
	eng, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer eng.Close()
	l, err := eng.Limits(ctx)
	if err != nil {
		return err
	}
	w := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "API state:\t%s\n", l.State)
	fmt.Fprintf(w, "Chunk size:\t%s\n", progress.Bytes(l.ChunkSizeBytes))
	fmt.Fprintf(w, "Largest file:\t%s\n", progress.Bytes(l.MaxFileSizeBytes))
	fmt.Fprintf(w, "Chunks in flight:\t%s\n", countOrNone(l.MaxChunksInFlight))
	fmt.Fprintf(w, "Chunks in flight per file:\t%s\n", countOrNone(l.MaxChunksInFlightPerFile))
	if l.BytesPerSecond != nil {
		fmt.Fprintf(w, "Speed limit:\t%s/s\n", progress.Bytes(*l.BytesPerSecond))
	} else {
		fmt.Fprintf(w, "Speed limit:\tnone stated\n")
	}
	fmt.Fprintf(w, "Download left today:\t%s\n", bytesOrNone(l.RemainingDownloadBytesToday))
	fmt.Fprintf(w, "Download left this month:\t%s\n", bytesOrNone(l.RemainingDownloadBytesThisMonth))
	fmt.Fprintf(w, "Upload left today:\t%s\n", bytesOrNone(l.RemainingUploadBytesToday))
	if l.RetryAfter > 0 {
		fmt.Fprintf(w, "Retry after:\t%s\n", progress.Duration(l.RetryAfter))
	}
	return w.Flush()
}

// ls lists files with their decrypted names.
func (a *app) ls(ctx context.Context, args []string) error {
	fs := a.newFlags("ls", "[--folder <id>|root | --folder-path <a/b>]")
	where := addFolderFlags(fs, "only files of this folder (\"root\" for the top level); default: all files", "only files of the folder at this path, for example releases/desktop")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usagef("ls takes no arguments, got %q (did you mean --folder?)", rest[0])
	}
	if err := where.check(); err != nil {
		return err
	}
	eng, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer eng.Close()
	folderID, err := a.folderID(ctx, eng, where, false)
	if err != nil {
		return err
	}
	files, err := eng.ListFiles(ctx, ulnivo.ListOptions{FolderID: folderID})
	if err != nil {
		return err
	}
	return a.printFiles(files)
}

// printFiles writes one aligned line per file; the stored names are made safe to print.
func (a *app) printFiles(files []ulnivo.File) error {
	w := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tSIZE\tCREATED\tFOLDER\tNAME")
	for _, f := range files {
		if f.Err != nil {
			fmt.Fprintf(w, "%s\t-\t%s\t%s\t(cannot be opened: %s)\n", f.ID, day(f.CreatedAt), orDash(f.FolderID), progress.Printable(f.Err.Error()))
			continue
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", f.ID, progress.Bytes(f.Size), day(f.CreatedAt), orDash(f.FolderID), progress.Printable(f.Name))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.Stderr, "%d files\n", len(files))
	return nil
}

func day(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.Local().Format("2006-01-02")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func countOrNone(n int) string {
	if n <= 0 {
		return "none stated"
	}
	return fmt.Sprint(n)
}

func bytesOrNone(n *int64) string {
	if n == nil {
		return "no limit stated"
	}
	return progress.Bytes(*n)
}
