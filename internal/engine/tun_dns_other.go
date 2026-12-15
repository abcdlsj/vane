//go:build !darwin

package engine

type capturedDHCPDNS struct {
	PrimaryDNS string
}

func captureTUNDNS(_, _ string) *capturedDHCPDNS             { return nil }
func applyTUNDNS(_ *capturedDHCPDNS)                         {}
func restoreTUNDNS(_ string)                                 {}
func healOrphanTUNDNS(_, _ string)                           {}
func injectDHCPDNSIntoSingBoxJSON(_ string, _ *capturedDHCPDNS) error { return nil }
