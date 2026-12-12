package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/ulnivo/cli/internal/progress"
	"github.com/ulnivo/sdk-go"
)

// folderFlags are the two ways to name a folder: by id, or by path of names.
type folderFlags struct {
	id, path *string
}

func addFolderFlags(fs *flag.FlagSet, idHelp, pathHelp string) folderFlags {
	return folderFlags{
		id:   fs.String("folder", "", idHelp),
		path: fs.String("folder-path", "", pathHelp+" (names separated by /; a name cannot contain a slash)"),
	}
}

func (f folderFlags) set() bool { return *f.id != "" || *f.path != "" }

// check refuses a command line that names the folder twice or gives an unusable path.
func (f folderFlags) check() error {
	if *f.id != "" && *f.path != "" {
		return usagef("give either a folder id or a folder path, not both")
	}
	if *f.path != "" {
		if _, err := parseFolderPath(*f.path); err != nil {
			return usagef("%v", err)
		}
	}
	return nil
}

// parseFolderPath splits "releases/desktop" into names. Spaces around a name are dropped, as the website does.
func parseFolderPath(path string) ([]string, error) {
	var names []string
	for _, part := range strings.Split(strings.Trim(path, "/"), "/") {
		name := strings.TrimSpace(part)
		if name == "" || name == "." || name == ".." {
			return nil, fmt.Errorf("folder path %q has an empty or relative name; write it like releases/desktop", path)
		}
		names = append(names, name)
	}
	return names, nil
}

// folderID turns the flags into a folder id ("" means not given). A path is looked up, and with create
// the missing folders are made when the token may.
func (a *app) folderID(ctx context.Context, eng Engine, f folderFlags, create bool) (string, error) {
	if *f.path == "" {
		return *f.id, nil
	}
	names, err := parseFolderPath(*f.path)
	if err != nil {
		return "", usagef("%v", err)
	}
	shown := strings.Join(names, "/")
	result, err := eng.ResolveFolder(ctx, names, ulnivo.FolderPathOptions{Create: create})
	if len(result.Created) > 0 {
		fmt.Fprintf(a.Stderr, "Created folder(s): %s\n", progress.Printable(strings.Join(result.Created, ", ")))
	}
	switch {
	case err == nil:
		return result.ID, nil
	case errors.Is(err, ulnivo.ErrFolderNotFound):
		return "", fmt.Errorf("folder %q does not exist (%w); \"ulnivo folders\" lists the folders", shown, err)
	case errors.Is(err, ulnivo.ErrMissingScope):
		return "", fmt.Errorf("folder %q: %w\nA token needs the read scope to find folders, and the folder scope to make missing ones; make the folder on the website or use another token", shown, err)
	}
	return "", fmt.Errorf("folder %q: %w", shown, err)
}

// folders lists the folders inside one folder, or all of them, with their decrypted names.
func (a *app) folders(ctx context.Context, args []string) error {
	fs := a.newFlags("folders", "[--parent <id>|root | --parent-path <a/b> | --all]")
	parent := fs.String("parent", "", "list the folders inside this folder (\"root\" for the top level; default)")
	parentPath := fs.String("parent-path", "", "list the folders inside the folder at this path")
	all := fs.Bool("all", false, "list every folder of the drive")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usagef("folders takes no arguments, got %q", rest[0])
	}
	where := folderFlags{id: parent, path: parentPath}
	if err := where.check(); err != nil {
		return err
	}
	if *all && where.set() {
		return usagef("give either --all or a parent, not both")
	}
	eng, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer eng.Close()
	parentID := rootFolder
	if *all {
		parentID = ""
	} else if where.set() {
		if parentID, err = a.folderID(ctx, eng, where, false); err != nil {
			return err
		}
	}
	list, err := eng.ListFolders(ctx, ulnivo.ListFoldersOptions{ParentID: parentID})
	if err != nil {
		return err
	}
	return a.printFolders(list)
}

const rootFolder = ulnivo.RootFolder

func (a *app) printFolders(list []ulnivo.Folder) error {
	w := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tPARENT\tCREATED\tNAME")
	for _, f := range list {
		name := progress.Printable(f.Name)
		if f.Err != nil {
			name = "(cannot be opened: " + progress.Printable(f.Err.Error()) + ")"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", f.ID, orDash(f.ParentID), day(f.CreatedAt), name)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(a.Stderr, "%d folders\n", len(list))
	return nil
}
