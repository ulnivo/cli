package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadRemove(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sub")
	if s, err := Load(dir); err != nil || s != (Settings{}) {
		t.Fatalf("missing file: %v, %v", s, err)
	}
	want := Settings{Server: "https://example.test", Token: "ulnivo_pat_secret"}
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(dir)
	if err != nil || got != want {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := os.Stat(Path(dir) + ".tmp"); err == nil {
		t.Fatal("temp file left behind")
	}
	if err := Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := Remove(dir); err != nil {
		t.Fatalf("second remove: %v", err)
	}
	if s, _ := Load(dir); s != (Settings{}) {
		t.Fatal("settings survived Remove")
	}
}

func TestSaveOverwrites(t *testing.T) {
	dir := t.TempDir()
	for _, token := range []string{"one", "two"} {
		if err := Save(dir, Settings{Server: "s", Token: token}); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := Load(dir); got.Token != "two" {
		t.Fatalf("got %q", got.Token)
	}
}

func TestLoadRejectsBadJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(Path(dir), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("want an error")
	}
}

func TestDir(t *testing.T) {
	got, err := Dir(func(k string) string {
		if k == "ULNIVO_CONFIG_DIR" {
			return "/x/y"
		}
		return ""
	})
	if err != nil || got != "/x/y" {
		t.Fatalf("got %q, %v", got, err)
	}
}
