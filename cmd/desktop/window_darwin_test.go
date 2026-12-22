//go:build darwin

package main

import (
	"bytes"
	"image/png"
	"math"
	"os"
	goruntime "runtime"
	"testing"
)

var mainThreadTasks = make(chan func())

func init() {
	goruntime.LockOSThread()
}

func TestMain(m *testing.M) {
	done := make(chan int, 1)
	go func() {
		done <- m.Run()
	}()
	for {
		select {
		case fn := <-mainThreadTasks:
			fn()
		case code := <-done:
			os.Exit(code)
		}
	}
}

func runOnMainThread(fn func()) {
	done := make(chan struct{})
	mainThreadTasks <- func() {
		defer close(done)
		fn()
	}
	<-done
}

func TestTrafficLightAlignment(t *testing.T) {
	var res trafficLightProbeResult
	runOnMainThread(func() {
		res = probeTrafficLightAlignment()
	})
	if !res.aligned {
		t.Fatal("expected VaneTrafficLightKeeper to install and align traffic lights")
	}
	if math.Abs(res.centerY-21.0) > 1.5 {
		t.Fatalf("expected traffic light centerY ~21pt (half of 42pt header), got %.2f", res.centerY)
	}
	if math.Abs(res.left-14.0) > 1.5 {
		t.Fatalf("expected traffic light left inset ~14pt, got %.2f", res.left)
	}
	if math.Abs(res.containerTopGap) > 1.0 {
		t.Fatalf("expected zero container top gap, got %.2f", res.containerTopGap)
	}
	if math.Abs(res.afterResizeCenterY-21.0) > 1.5 {
		t.Fatalf("expected traffic light alignment to survive resize, got %.2f", res.afterResizeCenterY)
	}
}

func TestWindowOffscreenRecovery(t *testing.T) {
	var res offscreenRecoveryProbeResult
	runOnMainThread(func() {
		res = probeOffscreenRecovery()
	})
	if !res.healed {
		t.Fatal("expected off-screen dimmed window to trigger self-heal")
	}
	if !res.onScreenAfter {
		t.Fatal("expected healed window to intersect a visible screen frame")
	}
	if math.Abs(res.alphaAfter-1.0) > 0.01 {
		t.Fatalf("expected healed window alpha=1.0, got %.2f", res.alphaAfter)
	}
}

func TestRenderMenuBarIconPNG(t *testing.T) {
	cases := []struct {
		name      string
		proxy     bool
		tun       bool
		mode      trayDisplayMode
		primary   string
		secondary string
		wantTpl   bool
		wantMinW  int
		wantMaxW  int
		wantH     int
	}{
		{"standby-icon", false, false, trayModeIcon, "", "", true, 40, 40, 44},
		{"proxy-icon", true, false, trayModeIcon, "", "", false, 40, 40, 44},
		{"tun-icon", false, true, trayModeIcon, "", "", false, 40, 40, 44},
		{"both-icon", true, true, trayModeIcon, "", "", false, 40, 40, 44},
		{"both-speed-idle", true, true, trayModeSpeed, "0B", "0B", false, 110, 118, 44},
		{"both-speed", true, true, trayModeSpeed, "420K", "5.8M", false, 110, 118, 44},
		{"proxy-latency", true, false, trayModeLatency, "HK", "42", false, 120, 170, 44},
		{"tun-latency-3d", false, true, trayModeLatency, "JP", "128", false, 120, 170, 44},
		{"latency-noregion", true, false, trayModeLatency, "", "56", false, 96, 140, 44},
	}
	for _, tc := range cases {
		var raw []byte
		var isTpl bool
		runOnMainThread(func() {
			raw, isTpl = renderMenuBarIconPNGWithAppearance(trayTemplateIcon, tc.proxy, tc.tun, tc.mode, tc.primary, tc.secondary, 0)
		})
		if isTpl != tc.wantTpl {
			t.Fatalf("%s: expected isTemplate=%v, got %v", tc.name, tc.wantTpl, isTpl)
		}
		if len(raw) < 100 {
			t.Fatalf("%s: expected non-empty PNG bytes, got %d", tc.name, len(raw))
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s: decode PNG: %v", tc.name, err)
		}
		b := img.Bounds()
		if b.Dx() < tc.wantMinW || b.Dx() > tc.wantMaxW || b.Dy() != tc.wantH {
			t.Fatalf("%s: expected width in [%d,%d] and height %d @2x PNG, got %dx%d", tc.name, tc.wantMinW, tc.wantMaxW, tc.wantH, b.Dx(), b.Dy())
		}
		// Optional visual preview dump when VANE_DUMP_TRAY_DIR is set
		if dir := os.Getenv("VANE_DUMP_TRAY_DIR"); dir != "" {
			_ = os.WriteFile(dir+"/light-"+tc.name+".png", raw, 0o644)
			var darkRaw []byte
			runOnMainThread(func() {
				darkRaw, _ = renderMenuBarIconPNGWithAppearance(trayTemplateIcon, tc.proxy, tc.tun, tc.mode, tc.primary, tc.secondary, 1)
			})
			_ = os.WriteFile(dir+"/dark-"+tc.name+".png", darkRaw, 0o644)
		}
	}
}

func TestSpeedTrayIconWidthIsConstant(t *testing.T) {
	samples := [][2]string{
		{"0B", "0B"}, {"999B", "12B"}, {"1.0K", "88.8K"}, {"420K", "5.8M"},
		{"999K", "999M"}, {"1.2G", "99.9G"}, {"111", "111B"},
	}
	width := -1
	for _, s := range samples {
		var raw []byte
		runOnMainThread(func() {
			raw, _ = renderMenuBarIconPNGWithAppearance(trayTemplateIcon, true, true, trayModeSpeed, s[0], s[1], 0)
		})
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%v: decode PNG: %v", s, err)
		}
		w := img.Bounds().Dx()
		if width == -1 {
			width = w
		} else if w != width {
			t.Fatalf("%v: speed icon width %d differs from %d; status item would jump", s, w, width)
		}
	}
}
