//go:build darwin

package idclient

import "os/exec"

// OSKeychainAvailable reports whether a macOS default keychain exists under the
// current HOME environment so isolated tests (empty TempDir HOME) avoid hanging
// or polluting the developer's login keychain.
func OSKeychainAvailable() bool {
	return exec.Command("/usr/bin/security", "default-keychain").Run() == nil
}
