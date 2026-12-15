package netwatch

import (
	"net/netip"
	"testing"
)

func TestParseTUNSubnet(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"198.19.0.1/30", "198.19.0.0/30"},
		{" 10.200.0.1/24 ", "10.200.0.0/24"},
		{"invalid", "198.19.0.0/30"},
		{"", "198.19.0.0/30"},
	}
	for _, tc := range cases {
		got := parseTUNSubnet(tc.in)
		want := netip.MustParsePrefix(tc.want)
		if got != want {
			t.Errorf("parseTUNSubnet(%q) = %s, want %s", tc.in, got, want)
		}
	}
}
