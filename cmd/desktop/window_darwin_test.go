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

func TestRenderMenuBarTemplatePNG(t *testing.T) {
	cases := []struct {
		name      string
		proxy     bool
		tun       bool
		showSpeed bool
		wantW     int
		wantH     int
	}{
		{"standby-icon", false, false, false, 40, 44},
		{"proxy-icon", true, false, false, 40, 44},
		{"tun-icon", false, true, false, 40, 44},
		{"both-icon", true, true, false, 40, 44},
		{"both-speed", true, true, true, 120, 44},
	}
	for _, tc := range cases {
		var raw []byte
		runOnMainThread(func() {
			raw = renderMenuBarTemplatePNG(trayTemplateIcon, tc.proxy, tc.tun, tc.showSpeed, "↑ 420K", "↓ 5.8M")
		})
		if len(raw) < 100 {
			t.Fatalf("%s: expected non-empty PNG bytes, got %d", tc.name, len(raw))
		}
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s: decode PNG: %v", tc.name, err)
		}
		b := img.Bounds()
		if b.Dx() != tc.wantW || b.Dy() != tc.wantH {
			t.Fatalf("%s: expected %dx%d @2x PNG, got %dx%d", tc.name, tc.wantW, tc.wantH, b.Dx(), b.Dy())
		}
	}
}
