//go:build !windows

package config

import (
	"os"
	"testing"
)

func TestOpenFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Settings{Server: "s", Token: "t"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(Path(dir), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("want an error for a readable file")
	}
}
