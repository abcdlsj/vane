//go:build darwin

package main

import (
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
