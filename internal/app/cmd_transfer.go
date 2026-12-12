package app

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"os"
	"path/filepath"

	"github.com/ulnivo/cli/internal/progress"
	"github.com/ulnivo/sdk-go"
)

// upload encrypts and uploads one local file.
func (a *app) upload(ctx context.Context, args []string) error {
	fs := a.newFlags("upload", "<file> [--name <stored name>] [--folder <id> | --folder-path <a/b>]")
	name := fs.String("name", "", "name stored with the file (default: the local file name)")
	where := addFolderFlags(fs, "folder id to upload into", "folder path to upload into, made if missing and the token has the folder scope")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return usagef("upload needs exactly one file, got %d", len(rest))
	}
	if err := where.check(); err != nil {
		return err
	}
	src, err := os.Open(rest[0])
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", rest[0])
	}
	storedName := firstNonEmpty(*name, filepath.Base(rest[0]))

	eng, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer eng.Close()
	folderID, err := a.folderID(ctx, eng, where, true)
	if err != nil {
		return err
	}

	meter := progress.New(a.Stderr, a.StderrIsTerminal, "upload "+storedName)
	defer meter.Finish()
	file, err := eng.Upload(ctx, src, info.Size(), ulnivo.UploadOptions{
		Name:        storedName,
		ContentType: contentType(storedName),
		FolderID:    folderID,
		Progress:    func(p ulnivo.Progress) { meter.Update(p.BytesDone, p.BytesTotal) },
	})
	meter.Finish()
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "Uploaded %s (%s)\nid: %s\n", progress.Printable(file.Name), progress.Bytes(file.Size), file.ID)
	return nil
}

// contentType guesses the type from the file extension.
func contentType(name string) string {
	t := mime.TypeByExtension(filepath.Ext(name))
	if media, _, err := mime.ParseMediaType(t); err == nil {
		return media
	}
	return "application/octet-stream"
}

// get downloads one file, or every file of a folder, into a local folder. Running it again resumes.
func (a *app) get(ctx context.Context, args []string) error {
	fs := a.newFlags("get", "<file id> | --folder <id> | --folder-path <a/b>  [-o <dir>]")
	var out string
	fs.StringVar(&out, "o", ".", "folder to save into")
	fs.StringVar(&out, "output", ".", "same as -o")
	where := addFolderFlags(fs, "download every file of this folder (\"root\" for the top level)", "download every file of the folder at this path, for example releases/desktop")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if err := where.check(); err != nil {
		return err
	}
	switch {
	case where.set() && len(rest) > 0:
		return usagef("give either a file id or a folder, not both")
	case !where.set() && len(rest) != 1:
		return usagef("get needs one file id (see \"ulnivo ls\"), --folder <id> or --folder-path <a/b>")
	}
	eng, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer eng.Close()
	if where.set() {
		folderID, err := a.folderID(ctx, eng, where, false)
		if err != nil {
			return err
		}
		return a.getFolder(ctx, eng, folderID, out)
	}
	_, err = a.getOne(ctx, eng, rest[0], rest[0], out)
	return err
}

// getOne downloads a file with a progress line and prints where it was saved.
func (a *app) getOne(ctx context.Context, eng Engine, id, label, dir string) (string, error) {
	meter := progress.New(a.Stderr, a.StderrIsTerminal, label)
	defer meter.Finish()
	path, file, err := eng.DownloadToFolder(ctx, id, dir, ulnivo.FolderDownloadOptions{
		Progress: func(p ulnivo.Progress) { meter.Update(p.BytesDone, p.BytesTotal) },
	})
	meter.Finish()
	if err != nil {
		return "", err
	}
	fmt.Fprintf(a.Stdout, "Saved %s (%s)\n", path, progress.Bytes(file.Size))
	return path, nil
}

// getFolder downloads the files of a folder one after another. A file already in dir with the same size
// is skipped, so running the command again continues where it stopped.
func (a *app) getFolder(ctx context.Context, eng Engine, folderID, dir string) error {
	files, err := eng.ListFiles(ctx, ulnivo.ListOptions{FolderID: folderID})
	if err != nil {
		return err
	}
	if len(files) == 0 {
		fmt.Fprintln(a.Stdout, "No files in that folder.")
		return nil
	}
	var failed, skipped int
	used := map[string]bool{}
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		label := fmt.Sprintf("[%d/%d] %s", i+1, len(files), f.Name)
		if f.Err != nil {
			fmt.Fprintf(a.Stderr, "%s: cannot be opened, skipped: %v\n", progress.Printable(label), f.Err)
			failed++
			continue
		}
		name := ulnivo.SafeFileName(f.Name, f.ID)
		if !used[name] && sameSizeExists(dir, name, f.Size) {
			fmt.Fprintf(a.Stdout, "Already there: %s\n", filepath.Join(dir, name))
			used[name] = true
			skipped++
			continue
		}
		used[name] = true
		if _, err := a.getOne(ctx, eng, f.ID, label, dir); err != nil {
			if ctx.Err() != nil {
				return err
			}
			fmt.Fprintf(a.Stderr, "%s: %v\n", progress.Printable(label), a.describe(err))
			failed++
		}
	}
	fmt.Fprintf(a.Stdout, "%d files in the folder, %d already there, %d failed.\n", len(files), skipped, failed)
	if failed > 0 {
		return errors.New("some files were not downloaded; run the same command again to retry them")
	}
	return nil
}

// sameSizeExists reports whether dir/name is a file of exactly size bytes.
func sameSizeExists(dir, name string, size int64) bool {
	info, err := os.Stat(filepath.Join(dir, name))
	return err == nil && info.Mode().IsRegular() && info.Size() == size
}
