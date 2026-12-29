//go:build !darwin

package idclient

// OSKeychainAvailable reports true on non-macOS hosts unless disabled via env.
func OSKeychainAvailable() bool {
	return true
}
