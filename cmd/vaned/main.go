// Command vaned is the standalone Vane routing daemon. It manages the sing-box
// runtime lifecycle independently of the desktop GUI and serves local IPC for
// both the Wails app and the `vane` CLI.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/abcdlsj/vane/internal/daemon"
	"github.com/abcdlsj/vane/internal/ipc"
)

var version = "0.1.0"

func main() {
	var (
		dataDir      string
		endpoint     string
		singBoxBin   string
		demoMode     bool
		isolatedMode bool
		showVer      bool
	)
	flag.StringVar(&dataDir, "data-dir", "", "Directory for Vane config, SQLite ledger, and runtime files")
	flag.StringVar(&endpoint, "socket", ipc.DefaultEndpoint(), "IPC listen endpoint (unix://... or tcp://...)")
	flag.StringVar(&singBoxBin, "sing-box", "", "Path to sing-box binary (auto-detected if omitted)")
	flag.BoolVar(&demoMode, "demo", false, "Run with clean synthetic demo data in an ephemeral workspace")
	flag.BoolVar(&isolatedMode, "isolated", false, "Force isolated simulator engine instead of real sing-box")
	flag.BoolVar(&showVer, "version", false, "Print version and exit")
	flag.Parse()

	if showVer {
		fmt.Printf("vaned %s\n", version)
		return
	}

	d, err := daemon.New(daemon.Options{
		Version:          version,
		DataDir:          dataDir,
		Endpoint:         endpoint,
		SingBoxBin:       singBoxBin,
		Isolated:         isolatedMode,
		Demo:             demoMode,
		EnableTCPProbe:   !demoMode,
		AllowSelfUpgrade: !demoMode,
	})
	if err != nil {
		log.Fatalf("init vaned: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := d.Start(ctx); err != nil {
		log.Fatalf("start vaned: %v", err)
	}
	defer func() { _ = d.Stop() }()

	log.Printf("vaned %s listening on %s", version, endpoint)
	<-ctx.Done()
	log.Printf("vaned shutting down cleanly")
}
