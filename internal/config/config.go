// Package config stores the server address and API token of the CLI in a private file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const fileName = "config.json"

// Settings is what login saves.
type Settings struct {
	Server string `json:"server"`
	Token  string `json:"token,omitempty"`
	// Drive is the drive to work in: an organization id, or the user's own id; empty lets the token decide.
	Drive string `json:"drive,omitempty"`
}

// Dir is the config folder: ULNIVO_CONFIG_DIR, else "ulnivo" in the user's config folder.
func Dir(getenv func(string) string) (string, error) {
	if dir := getenv("ULNIVO_CONFIG_DIR"); dir != "" {
		return dir, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("no config folder (set ULNIVO_CONFIG_DIR): %w", err)
	}
	return filepath.Join(base, "ulnivo"), nil
}

// Path is the config file inside dir.
func Path(dir string) string { return filepath.Join(dir, fileName) }

// Load reads the settings; a missing file gives empty settings.
func Load(dir string) (Settings, error) {
	var s Settings
	path := Path(dir)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := checkPrivate(path); err != nil {
		return s, err
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, fmt.Errorf("%s is not valid: %w", path, err)
	}
	return s, nil
}

// Save writes the settings so that only the current user can read them. It fails, leaving no file,
// when the file cannot be made private.
func Save(dir string, s Settings) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	path := Path(dir)
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := restrict(tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("could not make the config file private: %w", err)
	}
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Remove deletes the config file; a missing file is fine.
func Remove(dir string) error {
	err := os.Remove(Path(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
