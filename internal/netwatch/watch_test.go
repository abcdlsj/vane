package netwatch

import (
	"context"
	"sync"
	"testing"
	"time"
)

// An elevator ride drops Wi-Fi and re-joins with the same DHCP lease, so the
// fingerprint goes en0=A -> "" -> en0=A. That must still be reported, or the
// daemon never re-checks the engine after the link flap.
func TestWatchFingerprintReportsRecoveryWithSameAddress(t *testing.T) {
	seq := []string{"en0=10.0.0.2", "", "", "en0=10.0.0.2", "en0=10.0.0.2", "en8=10.0.1.3"}
	var mu sync.Mutex
	idx := 0
	fp := func() string {
		mu.Lock()
		defer mu.Unlock()
		if idx >= len(seq) {
			return seq[len(seq)-1]
		}
		v := seq[idx]
		idx++
		return v
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan [2]string, 8)
	go watchFingerprint(ctx, time.Millisecond, fp, func(prev, curr string) {
		got <- [2]string{prev, curr}
	})

	want := [][2]string{
		{"en0=10.0.0.2", "en0=10.0.0.2"},
		{"en0=10.0.0.2", "en8=10.0.1.3"},
	}
	for _, w := range want {
		select {
		case g := <-got:
			if g != w {
				t.Fatalf("onChange(%q, %q), want (%q, %q)", g[0], g[1], w[0], w[1])
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for onChange %v", w)
		}
	}
	select {
	case g := <-got:
		t.Fatalf("unexpected extra onChange %v", g)
	case <-time.After(50 * time.Millisecond):
	}
}
