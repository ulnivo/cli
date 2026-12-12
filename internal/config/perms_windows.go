//go:build windows

package config

import (
	"fmt"
	"os/exec"
	"os/user"
)

// restrict leaves the current user as the only one with access to path.
func restrict(path string) error {
	me, err := user.Current()
	if err != nil {
		return err
	}
	out, err := exec.Command("icacls", path, "/inheritance:r", "/grant:r", me.Username+":F").CombinedOutput()
	if err != nil {
		return fmt.Errorf("icacls: %w: %s", err, out)
	}
	return nil
}

// checkPrivate has nothing to check on Windows: restrict sets the access list when the file is written.
func checkPrivate(string) error { return nil }
