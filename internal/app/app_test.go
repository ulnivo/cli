package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ulnivo/cli/internal/config"
	"github.com/ulnivo/sdk-go"
)

const testToken = "ulnivo_pat_SECRETAUTHPART.SECRETUNLOCKPART"

// fakeEngine records what the commands ask and answers from its fields.
type fakeEngine struct {
	drive    ulnivo.Drive
	limits   ulnivo.Limits
	files    map[string][]ulnivo.File // by folder id
	listed   []string
	uploaded []uploadCall
	data     map[string]string // file id -> content to "download"
	failID   string
	closed   bool

	folderList    map[string][]ulnivo.Folder // by parent id
	listedFolders []string
	resolved      []resolveCall
	resolveErr    error
	created       []string
}

type uploadCall struct {
	opts ulnivo.UploadOptions
	body string
}

func (f *fakeEngine) Limits(context.Context) (ulnivo.Limits, error) { return f.limits, nil }

func (f *fakeEngine) ListFiles(_ context.Context, o ulnivo.ListOptions) ([]ulnivo.File, error) {
	f.listed = append(f.listed, o.FolderID)
	return f.files[o.FolderID], nil
}

func (f *fakeEngine) Upload(_ context.Context, src io.ReaderAt, size int64, o ulnivo.UploadOptions) (ulnivo.File, error) {
	buf := make([]byte, size)
	if _, err := src.ReadAt(buf, 0); err != nil && err != io.EOF {
		return ulnivo.File{}, err
	}
	f.uploaded = append(f.uploaded, uploadCall{opts: o, body: string(buf)})
	if o.Progress != nil {
		o.Progress(ulnivo.Progress{BytesDone: size, BytesTotal: size, ChunksDone: 1, ChunksTotal: 1})
	}
	return ulnivo.File{ID: "new-id", Name: o.Name, Size: size}, nil
}

func (f *fakeEngine) DownloadToFolder(_ context.Context, id, dir string, o ulnivo.FolderDownloadOptions) (string, ulnivo.File, error) {
	if id == f.failID {
		return "", ulnivo.File{}, errors.New("chunk 0: boom")
	}
	body := f.data[id]
	file := ulnivo.File{ID: id, Name: id + ".txt", Size: int64(len(body))}
	path := filepath.Join(dir, ulnivo.SafeFileName(file.Name, id))
	if o.Progress != nil {
		o.Progress(ulnivo.Progress{BytesDone: file.Size, BytesTotal: file.Size, ChunksDone: 1, ChunksTotal: 1})
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", file, err
	}
	return path, file, os.WriteFile(path, []byte(body), 0o644)
}

func (f *fakeEngine) Close() { f.closed = true }

func (f *fakeEngine) Drive() ulnivo.Drive { return f.drive }

// harness runs commands against a fake engine and a temporary config folder.
type harness struct {
	t       *testing.T
	eng     *fakeEngine
	env     map[string]string
	stdin   string
	opened  []ulnivo.Config
	openErr error
	drives  []ulnivo.Drive
	out     bytes.Buffer
	errOut  bytes.Buffer
}

func newHarness(t *testing.T) *harness {
	h := &harness{t: t, eng: &fakeEngine{files: map[string][]ulnivo.File{}, data: map[string]string{}, folderList: map[string][]ulnivo.Folder{}}}
	h.env = map[string]string{"ULNIVO_CONFIG_DIR": filepath.Join(t.TempDir(), "cfg")}
	return h
}

func (h *harness) run(args ...string) int {
	h.out.Reset()
	h.errOut.Reset()
	return Run(context.Background(), args, Deps{
		Stdin:  strings.NewReader(h.stdin),
		Stdout: &h.out,
		Stderr: &h.errOut,
		Getenv: func(k string) string { return h.env[k] },
		Open: func(_ context.Context, cfg ulnivo.Config) (Engine, error) {
			h.opened = append(h.opened, cfg)
			if h.openErr != nil {
				return nil, h.openErr
			}
			return h.eng, nil
		},
		ListDrives: func(context.Context, ulnivo.Config) ([]ulnivo.Drive, error) { return h.drives, nil },
		Version:    "test",
	})
}

// signedIn gives the harness a saved login.
func (h *harness) signedIn() {
	h.t.Helper()
	if err := config.Save(h.env["ULNIVO_CONFIG_DIR"], config.Settings{Server: "https://ulnivo.test", Token: testToken}); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) noToken() {
	h.t.Helper()
	for _, s := range []string{h.out.String(), h.errOut.String()} {
		if strings.Contains(s, "SECRETAUTHPART") || strings.Contains(s, "SECRETUNLOCKPART") {
			h.t.Fatalf("token printed:\n%s", s)
		}
	}
}

func TestUsageAndUnknownCommand(t *testing.T) {
	h := newHarness(t)
	if code := h.run(); code != exitUsage {
		t.Errorf("no args: exit %d", code)
	}
	if code := h.run("help"); code != exitOK || !strings.Contains(h.out.String(), "upload") {
		t.Errorf("help: exit %d, out %q", code, h.out.String())
	}
	if code := h.run("nope"); code != exitUsage || !strings.Contains(h.errOut.String(), "unknown command") {
		t.Errorf("unknown: exit %d, err %q", code, h.errOut.String())
	}
	if code := h.run("version"); code != exitOK || !strings.Contains(h.out.String(), "test") {
		t.Errorf("version: exit %d", code)
	}
}

func TestLoginSavesAfterCheckingTheToken(t *testing.T) {
	h := newHarness(t)
	h.env["ULNIVO_TOKEN"] = testToken
	if code := h.run("login", "--server", "https://ulnivo.test"); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.errOut.String())
	}
	h.noToken()
	if len(h.opened) != 1 || h.opened[0].Token != testToken || h.opened[0].BaseURL != "https://ulnivo.test" {
		t.Fatalf("sign-in not checked: %+v", h.opened)
	}
	if !h.eng.closed {
		t.Error("engine left open")
	}
	saved, _ := config.Load(h.env["ULNIVO_CONFIG_DIR"])
	if saved.Server != "https://ulnivo.test" || saved.Token != testToken {
		t.Fatalf("saved %+v", saved)
	}
}

func TestLoginTokenFromStdin(t *testing.T) {
	h := newHarness(t)
	h.stdin = testToken + "\r\n"
	if code := h.run("login", "--server", "https://ulnivo.test", "--token-stdin"); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.errOut.String())
	}
	if saved, _ := config.Load(h.env["ULNIVO_CONFIG_DIR"]); saved.Token != testToken {
		t.Fatalf("saved %+v", saved)
	}
}

func TestLoginFailureSavesNothingAndHidesToken(t *testing.T) {
	h := newHarness(t)
	h.env["ULNIVO_TOKEN"] = testToken
	h.openErr = errors.New("server rejected " + testToken)
	if code := h.run("login", "--server", "https://ulnivo.test"); code != exitError {
		t.Fatalf("exit %d", code)
	}
	h.noToken()
	if _, err := os.Stat(config.Path(h.env["ULNIVO_CONFIG_DIR"])); err == nil {
		t.Error("config saved after a failed sign-in")
	}
}

func TestLoginChecksArguments(t *testing.T) {
	h := newHarness(t)
	h.env["ULNIVO_TOKEN"] = testToken
	if code := h.run("login"); code != exitUsage {
		t.Errorf("no server: exit %d", code)
	}
	if code := h.run("login", "--server", "http://example.com"); code != exitError || !strings.Contains(h.errOut.String(), "https") {
		t.Errorf("plain http: exit %d, %q", code, h.errOut.String())
	}
	if code := h.run("login", "--server", "http://localhost:8080"); code != exitOK {
		t.Errorf("local http should work: %s", h.errOut.String())
	}
	delete(h.env, "ULNIVO_TOKEN")
	if code := h.run("login", "--server", "https://ulnivo.test"); code != exitUsage || !strings.Contains(h.errOut.String(), "Read-Host") {
		t.Errorf("no token: exit %d, %q", code, h.errOut.String())
	}
}

func TestLogoutAndConfig(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	if code := h.run("config"); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	h.noToken()
	for _, want := range []string{"https://ulnivo.test", "set (from config file"} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("config output lacks %q:\n%s", want, h.out.String())
		}
	}
	h.env["ULNIVO_TOKEN"] = testToken
	h.run("config")
	h.noToken()
	if !strings.Contains(h.out.String(), "environment variable ULNIVO_TOKEN") {
		t.Errorf("env source not shown:\n%s", h.out.String())
	}
	delete(h.env, "ULNIVO_TOKEN")
	if code := h.run("logout"); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	h.run("config")
	if !strings.Contains(h.out.String(), "token:       not set") {
		t.Errorf("token still set after logout:\n%s", h.out.String())
	}
}

func TestEnvironmentOverridesSavedSettings(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.env["ULNIVO_BASE_URL"] = "https://other.test"
	h.env["ULNIVO_TOKEN"] = "ulnivo_pat_ENV.TOKEN"
	if code := h.run("ls"); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	if got := h.opened[0]; got.BaseURL != "https://other.test" || got.Token != "ulnivo_pat_ENV.TOKEN" {
		t.Fatalf("opened with %+v", got)
	}
}

func TestCommandsNeedLogin(t *testing.T) {
	h := newHarness(t)
	for _, cmd := range []string{"ls", "limits", "get"} {
		args := []string{cmd}
		if cmd == "get" {
			args = append(args, "some-id")
		}
		if code := h.run(args...); code != exitError || !strings.Contains(h.errOut.String(), "ulnivo login") {
			t.Errorf("%s: exit %d, %q", cmd, code, h.errOut.String())
		}
	}
	if len(h.opened) != 0 {
		t.Error("tried to sign in without credentials")
	}
}

func TestLs(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.eng.files[""] = []ulnivo.File{
		{ID: "f1", Name: "report.pdf", Size: 2048, FolderID: "fold1", CreatedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)},
		{ID: "f2", Name: "evil\x1b[2Jname", Size: 5},
		{ID: "f3", Err: errors.New("file is damaged")},
	}
	h.eng.files["fold1"] = []ulnivo.File{{ID: "f1", Name: "report.pdf", Size: 2048}}
	if code := h.run("ls"); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	out := h.out.String()
	if strings.ContainsRune(out, 0x1b) {
		t.Error("control character reached the terminal")
	}
	for _, want := range []string{"report.pdf", "2.0 KiB", "fold1", "f3", "cannot be opened"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(h.errOut.String(), "3 files") {
		t.Errorf("no count: %q", h.errOut.String())
	}
	h.run("ls", "--folder", "fold1")
	if got := h.eng.listed[len(h.eng.listed)-1]; got != "fold1" {
		t.Errorf("listed folder %q", got)
	}
	if code := h.run("ls", "stray"); code != exitUsage {
		t.Errorf("stray argument: exit %d", code)
	}
}

func TestLimits(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	left := int64(5 << 30)
	h.eng.limits = ulnivo.Limits{State: "enabled", MaxChunksInFlight: 4, ChunkSizeBytes: 16 << 20, MaxFileSizeBytes: 2 << 30, RemainingDownloadBytesToday: &left}
	if code := h.run("limits"); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	for _, want := range []string{"enabled", "16.0 MiB", "5.0 GiB", "no limit stated"} {
		if !strings.Contains(h.out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, h.out.String())
		}
	}
}

func TestUpload(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	path := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := h.run("upload", path, "--folder", "fold1"); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	got := h.eng.uploaded[0]
	if got.body != "hello" || got.opts.Name != "notes.txt" || got.opts.ContentType != "text/plain" || got.opts.FolderID != "fold1" {
		t.Fatalf("upload call %+v", got)
	}
	if !strings.Contains(h.out.String(), "new-id") || !strings.Contains(h.errOut.String(), "100%") {
		t.Errorf("out %q, progress %q", h.out.String(), h.errOut.String())
	}
	h.run("put", "--name", "other.bin", path)
	if last := h.eng.uploaded[len(h.eng.uploaded)-1]; last.opts.Name != "other.bin" || last.opts.ContentType != "application/octet-stream" {
		t.Errorf("rename: %+v", last.opts)
	}
}

func TestUploadRefusesBadInput(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	if code := h.run("upload"); code != exitUsage {
		t.Errorf("no file: exit %d", code)
	}
	if code := h.run("upload", filepath.Join(t.TempDir(), "missing")); code != exitError {
		t.Errorf("missing file: exit %d", code)
	}
	if code := h.run("upload", t.TempDir()); code != exitError || !strings.Contains(h.errOut.String(), "not a regular file") {
		t.Errorf("folder: exit %d, %q", code, h.errOut.String())
	}
	if len(h.eng.uploaded) != 0 {
		t.Error("uploaded something")
	}
}

func TestGetOneFile(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.eng.data["abc"] = "content"
	dir := filepath.Join(t.TempDir(), "out")
	if code := h.run("get", "abc", "-o", dir); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "abc.txt")); err != nil || string(raw) != "content" {
		t.Fatalf("file: %q, %v", raw, err)
	}
	if !strings.Contains(h.out.String(), "Saved") || !strings.Contains(h.errOut.String(), "100%") {
		t.Errorf("out %q, progress %q", h.out.String(), h.errOut.String())
	}
	if code := h.run("get"); code != exitUsage {
		t.Errorf("no id: exit %d", code)
	}
	if code := h.run("get", "abc", "--folder", "x"); code != exitUsage {
		t.Errorf("both: exit %d", code)
	}
}

func TestGetFolderSkipsFinishedFilesAndContinuesAfterFailure(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.eng.files["fold1"] = []ulnivo.File{
		{ID: "a", Name: "a.txt", Size: 3},
		{ID: "b", Name: "b.txt", Size: 3},
		{ID: "c", Name: "c.txt", Size: 3},
	}
	h.eng.data["a"], h.eng.data["b"], h.eng.data["c"] = "aaa", "bbb", "ccc"
	h.eng.failID = "b"
	dir := t.TempDir()

	if code := h.run("get", "--folder", "fold1", "-o", dir); code != exitError {
		t.Fatalf("exit %d, want %d", code, exitError)
	}
	if !strings.Contains(h.errOut.String(), "boom") || !strings.Contains(h.errOut.String(), "run the same command again") {
		t.Errorf("failure not explained: %q", h.errOut.String())
	}
	for _, name := range []string{"a.txt", "c.txt"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s missing after a failure of another file", name)
		}
	}

	h.eng.failID = ""
	if code := h.run("get", "--folder", "fold1", "-o", dir); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	if strings.Count(h.out.String(), "Already there") != 2 || !strings.Contains(h.out.String(), "b.txt") {
		t.Errorf("rerun output:\n%s", h.out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "a (1).txt")); err == nil {
		t.Error("finished file downloaded twice")
	}
}

func TestInterruptedDownloadExplainsResume(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code := Run(ctx, []string{"get", "abc"}, Deps{
		Stdout: &h.out, Stderr: &h.errOut, Getenv: func(k string) string { return h.env[k] },
		Open: func(ctx context.Context, _ ulnivo.Config) (Engine, error) { return nil, ctx.Err() },
	})
	if code != exitError || !strings.Contains(h.errOut.String(), "run the same command again") {
		t.Errorf("exit %d, %q", code, h.errOut.String())
	}
}

func TestOptionsMayFollowArguments(t *testing.T) {
	fs := (&app{}).newFlags("x", "")
	o := fs.String("o", "", "")
	rest, err := parseFlags(fs, []string{"one", "-o", "dir", "two"})
	if err != nil || *o != "dir" || len(rest) != 2 || rest[0] != "one" || rest[1] != "two" {
		t.Fatalf("o=%q rest=%v err=%v", *o, rest, err)
	}
}

// folder tests

func (f *fakeEngine) ListFolders(_ context.Context, o ulnivo.ListFoldersOptions) ([]ulnivo.Folder, error) {
	f.listedFolders = append(f.listedFolders, o.ParentID)
	return f.folderList[o.ParentID], nil
}

func (f *fakeEngine) ResolveFolder(_ context.Context, names []string, o ulnivo.FolderPathOptions) (ulnivo.FolderPath, error) {
	f.resolved = append(f.resolved, resolveCall{names: names, create: o.Create})
	if f.resolveErr != nil {
		return ulnivo.FolderPath{}, f.resolveErr
	}
	return ulnivo.FolderPath{ID: "folder-" + strings.Join(names, "-"), Created: f.created}, nil
}

type resolveCall struct {
	names  []string
	create bool
}

func TestUploadIntoFolderPathCreatesIt(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.eng.created = []string{"desktop"}
	path := filepath.Join(t.TempDir(), "app.zip")
	if err := os.WriteFile(path, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := h.run("upload", path, "--folder-path", " releases / desktop /"); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	call := h.eng.resolved[0]
	if len(call.names) != 2 || call.names[0] != "releases" || call.names[1] != "desktop" || !call.create {
		t.Fatalf("resolve call %+v", call)
	}
	if got := h.eng.uploaded[0].opts.FolderID; got != "folder-releases-desktop" {
		t.Errorf("uploaded into %q", got)
	}
	if !strings.Contains(h.errOut.String(), "Created folder(s): desktop") {
		t.Errorf("creation not reported: %q", h.errOut.String())
	}
}

func TestFolderPathProblemsAreExplained(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	path := filepath.Join(t.TempDir(), "app.zip")
	if err := os.WriteFile(path, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.eng.resolveErr = fmt.Errorf("%w: %q: %w", ulnivo.ErrMissingScope, "x", errors.New("server said no"))
	if code := h.run("upload", path, "--folder-path", "releases"); code != exitError ||
		!strings.Contains(h.errOut.String(), "folder scope") || !strings.Contains(h.errOut.String(), `"releases"`) {
		t.Errorf("missing scope: exit %d, %q", code, h.errOut.String())
	}
	if len(h.eng.uploaded) != 0 {
		t.Error("uploaded although the folder could not be used")
	}
	h.eng.resolveErr = fmt.Errorf("%w: %q", ulnivo.ErrFolderNotFound, "releases")
	if code := h.run("ls", "--folder-path", "releases"); code != exitError || !strings.Contains(h.errOut.String(), "does not exist") {
		t.Errorf("not found: exit %d, %q", code, h.errOut.String())
	}
	if h.eng.resolved[len(h.eng.resolved)-1].create {
		t.Error("ls must not create folders")
	}
	for _, args := range [][]string{
		{"upload", path, "--folder", "id", "--folder-path", "a"},
		{"upload", path, "--folder-path", "a//b"},
		{"upload", path, "--folder-path", "../b"},
		{"get", "--folder-path", "/"},
	} {
		if code := h.run(args...); code != exitUsage {
			t.Errorf("%v: exit %d, %q", args, code, h.errOut.String())
		}
	}
}

func TestLsAndGetByFolderPath(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.eng.files["folder-releases"] = []ulnivo.File{{ID: "a", Name: "a.txt", Size: 3}}
	h.eng.data["a"] = "aaa"
	if code := h.run("ls", "--folder-path", "releases"); code != exitOK || !strings.Contains(h.out.String(), "a.txt") {
		t.Fatalf("ls: exit %d, %q %q", code, h.out.String(), h.errOut.String())
	}
	dir := t.TempDir()
	if code := h.run("get", "--folder-path", "releases", "-o", dir); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); err != nil {
		t.Error("file of the folder not saved")
	}
	if code := h.run("get", "some-id", "--folder-path", "releases"); code != exitUsage {
		t.Errorf("id and folder: exit %d", code)
	}
}

func TestFoldersCommand(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.eng.folderList[ulnivo.RootFolder] = []ulnivo.Folder{{ID: "f1", Name: "releases"}, {ID: "f2", Name: "bad\x1b[2Jname"}, {ID: "f3", Err: errors.New("file is damaged")}}
	h.eng.folderList[""] = append(h.eng.folderList[ulnivo.RootFolder], ulnivo.Folder{ID: "f4", ParentID: "f1", Name: "desktop"})
	if code := h.run("folders"); code != exitOK {
		t.Fatal(h.errOut.String())
	}
	out := h.out.String()
	if strings.ContainsRune(out, 0x1b) || !strings.Contains(out, "releases") || !strings.Contains(out, "cannot be opened") {
		t.Errorf("output:\n%s", out)
	}
	if h.eng.listedFolders[0] != ulnivo.RootFolder {
		t.Errorf("default parent %q", h.eng.listedFolders[0])
	}
	h.run("folders", "--all")
	if got := h.eng.listedFolders[1]; got != "" || !strings.Contains(h.out.String(), "desktop") {
		t.Errorf("--all: parent %q, out %q", got, h.out.String())
	}
	h.run("folders", "--parent", "f1")
	if got := h.eng.listedFolders[2]; got != "f1" {
		t.Errorf("--parent: %q", got)
	}
	h.run("folders", "--parent-path", "releases")
	if got := h.eng.listedFolders[3]; got != "folder-releases" {
		t.Errorf("--parent-path: %q", got)
	}
	if code := h.run("folders", "--all", "--parent", "f1"); code != exitUsage {
		t.Errorf("--all with --parent: exit %d", code)
	}
}

func TestParseFolderPath(t *testing.T) {
	for in, want := range map[string]string{"a": "a", "/a/b/": "a,b", " a b / c ": "a b,c"} {
		got, err := parseFolderPath(in)
		if err != nil || strings.Join(got, ",") != want {
			t.Errorf("%q: %v, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "/", "a//b", "a/./b", "a/..", " / "} {
		if _, err := parseFolderPath(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestLoginSavesTheDriveAndEveryCommandUsesIt(t *testing.T) {
	h := newHarness(t)
	h.env["ULNIVO_TOKEN"] = testToken
	const organization = "11111111-2222-4333-8444-555555555555"
	h.eng.drive = ulnivo.Drive{ID: organization, Name: "Acme", Organization: true}
	if code := h.run("login", "--server", "https://ulnivo.test", "--drive", organization); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.errOut.String())
	}
	if h.opened[0].DriveID != organization {
		t.Errorf("login checked drive %q, want the organization", h.opened[0].DriveID)
	}
	if saved, _ := config.Load(h.env["ULNIVO_CONFIG_DIR"]); saved.Drive != organization {
		t.Fatalf("saved %+v", saved)
	}
	delete(h.env, "ULNIVO_TOKEN")
	h.signedIn()
	if err := config.Save(h.env["ULNIVO_CONFIG_DIR"], config.Settings{Server: "https://ulnivo.test", Token: testToken, Drive: organization}); err != nil {
		t.Fatal(err)
	}
	if code := h.run("ls"); code != exitOK {
		t.Fatalf("ls: exit %d: %s", code, h.errOut.String())
	}
	if last := h.opened[len(h.opened)-1]; last.DriveID != organization {
		t.Errorf("ls opened drive %q, want the saved organization", last.DriveID)
	}
	h.env["ULNIVO_DRIVE"] = "other"
	if code := h.run("ls"); code != exitOK {
		t.Fatalf("ls: exit %d", code)
	}
	if last := h.opened[len(h.opened)-1]; last.DriveID != "other" {
		t.Errorf("the environment did not override: %q", last.DriveID)
	}
	if code := h.run("config"); code != exitOK || !strings.Contains(h.out.String(), "other") {
		t.Errorf("config does not show the drive: %s", h.out.String())
	}
}

func TestADriveErrorTellsWhatToDo(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.openErr = fmt.Errorf("%w: a, b", ulnivo.ErrDriveRequired)
	if code := h.run("ls"); code != exitError || !strings.Contains(h.errOut.String(), "login --drive") {
		t.Errorf("exit %d, stderr %q", code, h.errOut.String())
	}
}

func TestDrivesListsTheChoicesByNameAndMarksTheOneInUse(t *testing.T) {
	h := newHarness(t)
	h.signedIn()
	h.drives = []ulnivo.Drive{{ID: "u-1", Name: "Personal drive"}, {ID: "o-1", Name: "Acme", Organization: true}}
	if code := h.run("drives"); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.errOut.String())
	}
	out := h.out.String()
	if !strings.Contains(out, "Personal drive") || !strings.Contains(out, "Acme") || !strings.Contains(out, "o-1") || !strings.Contains(out, "No drive is chosen") {
		t.Errorf("drives output:\n%s", out)
	}
	h.env["ULNIVO_DRIVE"] = "acme"
	if code := h.run("drives"); code != exitOK || !strings.Contains(h.out.String(), "* Acme") || strings.Contains(h.out.String(), "No drive is chosen") {
		t.Errorf("a chosen drive is not marked:\n%s", h.out.String())
	}
	h.noToken()
}

func TestLoginWithSeveralDrivesListsThemAndSavesNothing(t *testing.T) {
	h := newHarness(t)
	h.env["ULNIVO_TOKEN"] = testToken
	h.drives = []ulnivo.Drive{{ID: "u-1", Name: "Personal drive"}, {ID: "o-1", Name: "Acme", Organization: true}}
	h.openErr = fmt.Errorf("%w: Personal drive (u-1), Acme (o-1)", ulnivo.ErrDriveRequired)
	if code := h.run("login", "--server", "https://ulnivo.test"); code != exitError {
		t.Fatalf("exit %d, want %d", code, exitError)
	}
	if !strings.Contains(h.errOut.String(), "Acme") || !strings.Contains(h.errOut.String(), "login --drive") {
		t.Errorf("the choices are not shown:\n%s", h.errOut.String())
	}
	if saved, _ := config.Load(h.env["ULNIVO_CONFIG_DIR"]); saved.Token != "" {
		t.Errorf("saved %+v although no drive was chosen", saved)
	}
}

func TestLoginByNameSavesTheIdAndPrintsTheDrive(t *testing.T) {
	h := newHarness(t)
	h.env["ULNIVO_TOKEN"] = testToken
	h.eng.drive = ulnivo.Drive{ID: "o-1", Name: "Acme", Organization: true}
	if code := h.run("login", "--server", "https://ulnivo.test", "--drive", "acme"); code != exitOK {
		t.Fatalf("exit %d: %s", code, h.errOut.String())
	}
	if h.opened[0].DriveID != "acme" || !strings.Contains(h.out.String(), "Drive: Acme (o-1)") {
		t.Errorf("sign-in %+v, output %q", h.opened, h.out.String())
	}
	if saved, _ := config.Load(h.env["ULNIVO_CONFIG_DIR"]); saved.Drive != "o-1" {
		t.Errorf("saved %+v, want the drive id", saved)
	}
}
