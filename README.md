# ulnivo (command-line tool) 

Command-line tool for [Ulnivo](https://github.com/ulnivo). With an API token it lists, uploads and downloads your files. It is a thin command layer over the [sdk-go](../sdk-go): all encryption, chunking, retries and resume happen in the SDK, on your device. The server only sees sealed bytes.

> Ulnivo is a free service with no promises: limits and the API may change or stop. Keep your own copies of anything you cannot lose.

## Install

Download the binary for your system from the [Releases](https://github.com/ulnivo/cli/releases) page (Windows, Linux and macOS, amd64 and arm64), together with `checksums.txt`, and check it:

```powershell
(Get-FileHash .\ulnivo-v0.1.0-windows-amd64.exe -Algorithm SHA256).Hash.ToLower()   # compare with checksums.txt
```

Or build it yourself. Requires Go 1.24 or newer:

```
go install github.com/ulnivo/cli@latest
```

The binary is then named `cli`; rename it to `ulnivo` (`ulnivo.exe` on Windows). Releases are built by the workflow in `.github/workflows/release.yml` when a `v*` tag is pushed.

## Development

The CLI imports [sdk-go](https://github.com/ulnivo/sdk-go). To work against a local checkout next to this folder, make a Go workspace (the `go.work` file is git-ignored):

```
go work init . ../sdk-go
go build -o ulnivo.exe .
go test ./...
```

## Sign in

Make an API token on the website (Account menu, API tokens). A token has the form `ulnivo_pat_<authPart>.<unlockPart>`; use the `read` scope to list and download, `upload` to upload, and `folder` to make folders (a token with only `folder` can do nothing else, so add `read` too: finding a folder by path needs it).

The token is never taken from a command-line argument, and no command prints it. Two ways to give it:

- **Environment**: set `ULNIVO_BASE_URL` and `ULNIVO_TOKEN`, and `ULNIVO_DRIVE` for an organization drive. They override anything saved.
- **Saved login**: `ulnivo login` checks the token against the server, then saves the server address and token in `config.json` in your user config folder (`%APPDATA%\ulnivo` on Windows; override with `ULNIVO_CONFIG_DIR`). On Windows the file's access list is reduced to your user only; on other systems it is mode 600 and a more open file is refused. If the file cannot be made private, nothing is saved.

```powershell
$env:ULNIVO_TOKEN = Read-Host "token"
.\ulnivo.exe login --server https://your-ulnivo-server
Remove-Item Env:ULNIVO_TOKEN
```

**Organization drives.** Run `ulnivo drives` to see which drives your token can work in, by name. A token that can work in one drive uses it without any setting. If it can work in several, `ulnivo login` lists them and you choose one with `--drive "<name>"` (or `ULNIVO_DRIVE`); the name or the id both work. To work in an organization drive, make the token on the website with that organization chosen as its drive; a token with no drive list never gets an organization key. Folders are made where your role in the organization allows it. After the organization rotates its key (a member is removed) the token stops and you make a new one.

The server address must use `https`; plain `http` is accepted only for `localhost`.

## Commands

| Command | What it does |
| --- | --- |
| `ulnivo login [--server URL] [--drive NAME] [--token-stdin]` | Check the token and save the login (and the drive, if given). |
| `ulnivo drives` | List the drives this token can work in, by name, with ids. |
| `ulnivo logout` | Delete the saved login. |
| `ulnivo config` | Show the server, the drive and where the token comes from (never the token). |
| `ulnivo limits` | Show what the server allows this token now: API state, chunk and file size, speed, allowance left. |
| `ulnivo ls [--folder ID\|root \| --folder-path a/b]` | List files with decrypted names, sizes and folder ids. |
| `ulnivo folders [--parent ID\|root \| --parent-path a/b \| --all]` | List folders with decrypted names (default: the top level). |
| `ulnivo upload <file> [--name N] [--folder ID \| --folder-path a/b]` | Encrypt and upload a file (`put` also works). With a path, missing folders are made. |
| `ulnivo get <file id> [-o DIR]` | Download and decrypt a file into a folder (default: the current folder). |
| `ulnivo get --folder ID \| --folder-path a/b [-o DIR]` | Download every file of a folder. |

Progress goes to standard error: one redrawn line on a terminal (percent, bar, size, speed, time left), a line per 10 percent otherwise. Results go to standard output.

### Resume

`get` writes `<name>.ulnivo-part` and a small `.json` record next to it. If a download stops (Ctrl+C, network, restart), run the same command again and only the missing chunks are fetched. A finished file is never overwritten: a second download of the same name gets ` (1)`. With `--folder`, a file already in the folder with the same size is skipped, so rerunning continues where it stopped.

### Folders and paths

`--folder` takes a folder id. `--folder-path releases/desktop` takes names separated by `/`, so a name cannot contain a slash; spaces around a name are dropped and `.`, `..` and empty names are refused. Capitals do not matter when finding a folder.

- `upload --folder-path` makes the folders that are missing, if the token has the `folder` scope, and says which it made. Without that scope it stops before uploading and tells you to make the folder on the website or use another token. A folder that already exists needs no `folder` scope, only `read`.
- `ls`, `get` and `folders --parent-path` never make folders.
- Folders can only be made in your personal drive.

### Exit codes

0 success, 1 failure, 2 wrong command line.

## Limits of this version

- Folders cannot be renamed, moved or deleted here, and a folder name cannot contain a slash.
- Uploads do not resume across restarts (SDK behavior). Downloads do.
- Uploading a whole local folder is not included.
- Personal drive only: organization files are not available to API tokens yet.

## Test

```
go test ./...
```

The tests use a fake SDK engine and a temporary config folder; nothing contacts a real server.

## License

Apache-2.0, see [LICENSE](LICENSE).
