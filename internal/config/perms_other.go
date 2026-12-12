//go:build !windows

package config

import (
	"fmt"
	"os"
)

// restrict makes path readable by its owner only.
func restrict(path string) error { return os.Chmod(path, 0o600) }

// checkPrivate refuses a config file that other users can read.
func checkPrivate(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%s can be read by other users; run: chmod 600 %s", path, path)
	}
	return nil
}
