//go:build windows

package config

import (
	"os/exec"
	"strings"
	"testing"
)

// The saved file must not be open to groups such as Everyone or Users.
func TestSavedFileHasNoBroadAccess(t *testing.T) {
	dir := t.TempDir()
	if err := Save(dir, Settings{Server: "s", Token: "t"}); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("icacls", Path(dir)).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	for _, broad := range []string{"Everyone", `BUILTIN\Users`, "Authenticated Users"} {
		if strings.Contains(string(out), broad) {
			t.Fatalf("%s has access:\n%s", broad, out)
		}
	}
}
