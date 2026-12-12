# Contributing

Small fixes and clear bug reports are welcome. Ulnivo is a free service with no promises, so larger changes are best discussed in an issue first.

- This tool only parses commands and prints progress. Encryption, chunking, retries and resume belong in [sdk-go](https://github.com/ulnivo/sdk-go).
- Go 1.24 or newer, standard library plus sdk-go only.
- Run `gofmt`, `go vet ./...` and `go test ./...` before opening a pull request. Tests use a fake SDK engine and never contact a real server.
- For local work against a checkout of sdk-go next to this folder, make a `go.work` file (it is git-ignored): `go work init . ../sdk-go`.
