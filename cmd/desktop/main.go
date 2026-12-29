// Command desktop is the cross-platform Wails v3 desktop console and
// Menubar / System Tray shell for Vane (macOS & Windows).
package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/abcdlsj/vane/frontend"
	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/daemon"
	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/abcdlsj/vane/internal/model"
	"github.com/abcdlsj/vane/internal/updater"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

var version = "0.1.0"

// Optional build-time account server injected via -ldflags "-X main.buildAccountURL=..."
// Empty in open-source / CI builds (Scheme 2 pure-local default).
var buildAccountURL string

//go:embed assets/tray-template@2x.png
var trayTemplateIcon []byte

//go:embed assets/tray-color.png
var trayColorIcon []byte

func main() {
	var (
		dataDir      string
		endpoint     string
		singBoxBin   string
		serveHTTP    string
		demoMode     bool
		isolatedMode bool
	)
	flag.StringVar(&dataDir, "data-dir", "", "Directory for Vane config and SQLite state")
	flag.StringVar(&endpoint, "socket", ipc.DefaultEndpoint(), "Daemon IPC endpoint")
	flag.StringVar(&singBoxBin, "sing-box", "", "Optional path to sing-box binary (auto-detected if omitted)")
	flag.StringVar(&serveHTTP, "serve-http", "", "Optional loopback HTTP address (e.g. 127.0.0.1:19198) to serve UI headlessly without opening native window")
	flag.BoolVar(&demoMode, "demo", false, "Run with clean synthetic demo data in an ephemeral workspace (ideal for screenshots)")
	flag.BoolVar(&isolatedMode, "isolated", false, "Force isolated simulator engine instead of real sing-box")
	flag.Parse()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		backendMu        sync.RWMutex
		embedded         *daemon.Daemon
		extClient        *ipc.Client
		apiHandler       http.Handler
		attachedExternal bool
		tray             *application.SystemTray
		trayMu           sync.Mutex
		lastTrayImage    []byte
		lastTrayTemplate bool
		accSvc           *accountService
	)

	getBackend := func() (*daemon.Daemon, *ipc.Client, http.Handler, bool) {
		backendMu.RLock()
		defer backendMu.RUnlock()
		return embedded, extClient, apiHandler, attachedExternal
	}

	updateTrayLabel := func() {
		trayMu.Lock()
		tr := tray
		trayMu.Unlock()
		if tr == nil {
			return
		}
		emb, cli, _, _ := getBackend()
		var snap model.TopologySnapshot
		var prefs model.UIPreferences
		switch {
		case emb != nil:
			snap = emb.Snapshot()
			prefs = emb.GetPreferences()
		case cli != nil:
			tctx, tcancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			defer tcancel()
			if err := cli.Get(tctx, "/v1/status", &snap); err != nil {
				return
			}
			_ = cli.Get(tctx, "/v1/prefs", &prefs)
		default:
			return
		}
		mode := prefs.MenuBar
		if mode == "" {
			mode = "icon"
		}

		// Find active PROXY summary for tooltip & optional latency readout
		latencyLabel := ""
		regionCode := ""
		rttText := "—"
		for _, g := range snap.Groups {
			if g.Tag == "PROXY" {
				latencyLabel = g.Selected
				for _, n := range snap.Nodes {
					if n.Tag == g.Selected {
						if len(n.Region) >= 2 && len(n.Region) <= 3 {
							regionCode = strings.ToUpper(n.Region)
						}
						if n.RTTMs > 0 {
							rttText = fmt.Sprintf("%d", n.RTTMs)
							latencyLabel = fmt.Sprintf("%s %dms", n.Region, n.RTTMs)
						} else {
							rttText = "—"
							latencyLabel = fmt.Sprintf("%s !", n.Region)
						}
						break
					}
				}
				break
			}
		}

		if runtime.GOOS == "darwin" {
			applyTray := func(img []byte, isTemplate bool) {
				// Re-setting an identical image still makes the status bar
				// re-layout the item; skip it when nothing visible changed.
				trayMu.Lock()
				same := lastTrayTemplate == isTemplate && bytes.Equal(lastTrayImage, img)
				if !same {
					lastTrayImage = img
					lastTrayTemplate = isTemplate
				}
				trayMu.Unlock()
				if same {
					return
				}
				if isTemplate {
					tr.SetTemplateIcon(img)
				} else {
					tr.SetIcon(img)
				}
				fixMenuBarIconAspect(isTemplate)
				tr.SetLabel("")
			}
			switch mode {
			case "speed":
				upStr := fmtCompactRate(snap.UpBps)
				downStr := fmtCompactRate(snap.DownBps)
				img, isTpl := renderMenuBarIconPNG(trayTemplateIcon, snap.SystemProxy, snap.TUNEnabled, trayModeSpeed, upStr, downStr)
				applyTray(img, isTpl)
			case "latency":
				img, isTpl := renderMenuBarIconPNG(trayTemplateIcon, snap.SystemProxy, snap.TUNEnabled, trayModeLatency, regionCode, rttText)
				applyTray(img, isTpl)
			default: // "icon" — pure state-aware icon only
				img, isTpl := renderMenuBarIconPNG(trayTemplateIcon, snap.SystemProxy, snap.TUNEnabled, trayModeIcon, "", "")
				applyTray(img, isTpl)
			}
		}
		modeDesc := "Standby"
		switch {
		case snap.SystemProxy && snap.TUNEnabled:
			modeDesc = "Proxy + TUN"
		case snap.TUNEnabled:
			modeDesc = "TUN"
		case snap.SystemProxy:
			modeDesc = "System Proxy"
		}
		tr.SetTooltip(fmt.Sprintf("Vane · %s · %s · %s", snap.SceneName, modeDesc, latencyLabel))
	}

	startEmbedded := func() error {
		daemonEndpoint := endpoint
		if demoMode {
			daemonEndpoint = "" // Ephemeral demo mode does not hijack default IPC socket
		}
		d, err := daemon.New(daemon.Options{
			Version:        version,
			DataDir:        dataDir,
			Endpoint:       daemonEndpoint,
			SingBoxBin:     singBoxBin,
			Isolated:       isolatedMode,
			Demo:           demoMode,
			EnableTCPProbe: !demoMode,
			OnChange: func(_ string) {
				go updateTrayLabel()
				if accSvc != nil {
					accSvc.NotifyLocalChange()
				}
			},
		})
		if err != nil {
			return fmt.Errorf("init embedded daemon: %w", err)
		}
		if err := d.Start(ctx); err != nil {
			return fmt.Errorf("start embedded daemon: %w", err)
		}
		backendMu.Lock()
		embedded = d
		extClient = nil
		apiHandler = d.Handler()
		attachedExternal = false
		backendMu.Unlock()
		if demoMode {
			log.Printf("started Vane in ephemeral --demo mode")
		} else {
			log.Printf("started embedded vaned on %s", daemonEndpoint)
		}
		return nil
	}

	stopEmbeddedDaemonOnly := func() {
		backendMu.Lock()
		d := embedded
		embedded = nil
		backendMu.Unlock()
		if d != nil {
			_ = d.Stop()
		}
	}

	attachExternal := func(ep string) {
		cli := ipc.NewClient(ep)
		backendMu.Lock()
		embedded = nil
		extClient = cli
		apiHandler = newIPCProxyHandler(cli)
		attachedExternal = true
		backendMu.Unlock()
		log.Printf("connected to external vaned at %s", ep)
	}

	// In --demo mode, always boot an isolated ephemeral daemon so we never touch
	// the user's real config, database, or live daemon socket.
	if !demoMode {
		probeClient := ipc.NewClient(endpoint)
		var pingOut map[string]any
		if err := probeClient.Get(ctx, "/v1/status", &pingOut); err == nil {
			attachExternal(endpoint)
			if runtime.GOOS == "darwin" {
				go func() {
					st := probeTUNServiceStatus(ctx, true)
					if !st.Running || !st.UpdateAvailable || !st.SelfUpgradeReady {
						return
					}
					log.Printf("detected stale vaned (running=%s bundled=%s); starting zero-downtime self-upgrade", st.RunningVersion, st.BundledVersion)
					upgraded, err := trySilentTUNServiceUpgrade(ctx)
					if err != nil {
						log.Printf("automatic vaned self-upgrade skipped/failed: %v", err)
						return
					}
					if upgraded {
						attachExternal(tunServiceEndpoint)
						updateTrayLabel()
						log.Printf("vaned upgraded seamlessly to %s", version)
					}
				}()
			}
		}
	}

	if _, _, _, isExt := getBackend(); !isExt {
		if err := startEmbedded(); err != nil {
			log.Fatalf("%v", err)
		}
	}
	var stopEmbeddedOnce sync.Once
	stopEmbedded := func() {
		stopEmbeddedOnce.Do(func() {
			cancel()
			stopEmbeddedDaemonOnly()
		})
	}
	defer stopEmbedded()

	// Guarantee clean sing-box teardown on SIGINT/SIGTERM so no orphan process remains.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		select {
		case <-sigCh:
			stopEmbedded()
			os.Exit(0)
		case <-ctx.Done():
		}
	}()

	var (
		appRef *application.App
		upd    *updater.Manager
	)
	upd = updater.New(updater.Config{
		CurrentVersion: version,
		DataDir:        dataDir,
		EnableApply:    !demoMode && serveHTTP == "",
		OnQuit: func() {
			stopEmbedded()
			if appRef != nil {
				appRef.Quit()
			}
		},
	})
	if !demoMode && serveHTTP == "" {
		upd.Start(ctx)
	}

	accountDataDir := dataDir
	if demoMode {
		accountDataDir = filepath.Join(os.TempDir(), fmt.Sprintf("vane-demo-account-%d", os.Getpid()))
	} else if accountDataDir == "" {
		if defDir, err := config.DefaultDataDir(); err == nil {
			accountDataDir = defDir
		}
	}
	var accErr error
	accSvc, accErr = newAccountService(accountServiceConfig{
		DataDir:        accountDataDir,
		AppVersion:     version,
		BuildServerURL: buildAccountURL,
		GetBackend:     getBackend,
		OpenBrowser: func(rawURL string) error {
			if appRef == nil {
				return fmt.Errorf("desktop application not ready")
			}
			return appRef.Browser.OpenURL(rawURL)
		},
		OnSynced: func(prefsChanged, _ bool) {
			if prefsChanged {
				go updateTrayLabel()
			}
		},
	})
	if accErr != nil {
		log.Printf("account service disabled: %v", accErr)
	} else if deepLink := extractDeepLinkArgs(os.Args[1:]); deepLink != "" {
		accSvc.HandleDeepLink(ctx, deepLink)
	}
	defer func() {
		accSvc.Close()
		if demoMode && accountDataDir != "" {
			_ = os.RemoveAll(accountDataDir)
		}
	}()

	distFS, err := fs.Sub(frontend.Dist, "dist")
	if err != nil {
		log.Fatalf("embed frontend/dist: %v", err)
	}
	staticServer := http.FileServer(http.FS(distFS))

	var (
		mainWin        *application.WebviewWindow
		popWin         *application.WebviewWindow
		ensureWebView  func()
		revealMainOnce sync.Once
		fitMu          sync.Mutex
		popH           = 324
	)

	revealMain := func() {
		revealMainOnce.Do(func() {
			showAndActivateWindow(mainWin, ensureWebView, 220*time.Millisecond)
		})
	}

	openMainWindow := func(tab string) {
		if mainWin == nil {
			return
		}
		if tab != "" {
			mainWin.ExecJS(fmt.Sprintf("window.location.hash = '#/%s';", tab))
		}
		showAndActivateWindow(mainWin, ensureWebView, 120*time.Millisecond)
		if popWin != nil {
			// Hide the popover after mainWin is scheduled to show & activate on the
			// main thread so Vane never drops to zero visible windows mid-transition.
			application.InvokeAsync(func() {
				popWin.Hide()
			})
		}
	}

	rootHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/account/"):
			accSvc.handleHTTP(w, r)
			return
		case strings.HasPrefix(r.URL.Path, "/api/v1/"):
			_, _, h, _ := getBackend()
			if h == nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "daemon is switching, please retry"})
				return
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, "/api")
			h.ServeHTTP(w, r2)
			if isAccountSyncTriggerPath(r.URL.Path, r.Method) {
				accSvc.NotifyLocalChange()
			}
			return
		case r.URL.Path == "/api/tun-service" && r.Method == http.MethodGet:
			_, _, _, isExt := getBackend()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(probeTUNServiceStatus(r.Context(), isExt))
			return
		case r.URL.Path == "/api/tun-service/install" && r.Method == http.MethodPost:
			var req struct {
				EnableTUN bool `json:"enable_tun"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.Header().Set("Content-Type", "application/json")
			if demoMode {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "TUN service install is disabled in demo mode"})
				return
			}
			// Stop embedded daemon before bootstrapping the privileged LaunchDaemon so
			// sing-box ports (:17890 / :19090) are released cleanly.
			wasEmbedded := false
			if emb, _, _, _ := getBackend(); emb != nil {
				wasEmbedded = true
				stopEmbeddedDaemonOnly()
			}
			if err := installTUNService(r.Context(), dataDir, singBoxBin); err != nil {
				if wasEmbedded {
					_ = startEmbedded()
				}
				code := http.StatusInternalServerError
				cancelled := errors.Is(err, errTUNServiceCancelled)
				if cancelled {
					code = http.StatusConflict
				}
				w.WriteHeader(code)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":     err.Error(),
					"cancelled": cancelled,
				})
				return
			}
			if err := waitForTUNServiceReady(r.Context(), 6*time.Second); err != nil {
				if wasEmbedded {
					_ = startEmbedded()
				}
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
				return
			}
			attachExternal(tunServiceEndpoint)
			var tunRes *model.ApplyResult
			if req.EnableTUN {
				_, cli, _, _ := getBackend()
				if cli != nil {
					var res model.ApplyResult
					tctx := ipc.WithClient(r.Context(), "desktop-tun-service")
					if err := cli.Post(tctx, "/v1/tun", map[string]bool{"enabled": true}, &res); err == nil {
						tunRes = &res
					} else {
						tunRes = &model.ApplyResult{Error: err.Error()}
					}
				}
			}
			go updateTrayLabel()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":     probeTUNServiceStatus(r.Context(), true),
				"tun_result": tunRes,
			})
			return
		case r.URL.Path == "/api/tun-service/upgrade" && r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "application/json")
			if demoMode {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "TUN service upgrade is disabled in demo mode"})
				return
			}
			_, _, _, isExt := getBackend()
			st := probeTUNServiceStatus(r.Context(), isExt)
			if st.Running && st.SelfUpgradeReady {
				upgraded, err := trySilentTUNServiceUpgrade(r.Context())
				if err == nil {
					if upgraded {
						attachExternal(tunServiceEndpoint)
						go updateTrayLabel()
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status": probeTUNServiceStatus(r.Context(), true),
						"silent": true,
					})
					return
				}
				log.Printf("silent vaned upgrade failed (%v); falling back to privileged in-place upgrade", err)
			}
			wasEmbedded := false
			if emb, _, _, _ := getBackend(); emb != nil {
				wasEmbedded = true
				stopEmbeddedDaemonOnly()
			}
			if err := installTUNService(r.Context(), dataDir, singBoxBin); err != nil {
				if wasEmbedded {
					_ = startEmbedded()
				}
				code := http.StatusInternalServerError
				cancelled := errors.Is(err, errTUNServiceCancelled)
				if cancelled {
					code = http.StatusConflict
				}
				w.WriteHeader(code)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":     err.Error(),
					"cancelled": cancelled,
				})
				return
			}
			if err := waitForTUNServiceReady(r.Context(), 6*time.Second); err != nil {
				if wasEmbedded {
					_ = startEmbedded()
				}
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
				return
			}
			attachExternal(tunServiceEndpoint)
			go updateTrayLabel()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": probeTUNServiceStatus(r.Context(), true),
				"silent": false,
			})
			return
		case r.URL.Path == "/api/tun-service/uninstall" && r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "application/json")
			if demoMode {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "TUN service uninstall is disabled in demo mode"})
				return
			}
			// Cleanly turn off TUN before tearing down the privileged daemon.
			if _, cli, _, isExt := getBackend(); isExt && cli != nil {
				var res model.ApplyResult
				tctx := ipc.WithClient(r.Context(), "desktop-tun-service")
				_ = cli.Post(tctx, "/v1/tun", map[string]bool{"enabled": false}, &res)
			}
			if err := uninstallTUNService(r.Context()); err != nil {
				code := http.StatusInternalServerError
				cancelled := errors.Is(err, errTUNServiceCancelled)
				if cancelled {
					code = http.StatusConflict
				}
				w.WriteHeader(code)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"error":     err.Error(),
					"cancelled": cancelled,
				})
				return
			}
			if err := startEmbedded(); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
				return
			}
			go updateTrayLabel()
			_ = json.NewEncoder(w).Encode(probeTUNServiceStatus(r.Context(), false))
			return
		case r.URL.Path == "/api/autostart" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]bool{"enabled": isAutoStartEnabled()})
			return
		case r.URL.Path == "/api/autostart" && r.Method == http.MethodPost:
			var req struct {
				Enabled bool `json:"enabled"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			if err := setAutoStartEnabled(req.Enabled); err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]bool{"enabled": isAutoStartEnabled()})
			return
		case r.URL.Path == "/api/updater/status" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(upd.Status())
			return
		case r.URL.Path == "/api/updater/check" && r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(upd.CheckManual(r.Context()))
			return
		case r.URL.Path == "/api/updater/apply" && r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "application/json")
			if err := upd.Apply(); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(upd.Status())
			return
		case r.URL.Path == "/api/updater/restart" && r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "application/json")
			if err := upd.CommitRestart(nil); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(upd.Status())
			return
		case r.URL.Path == "/api/window/ready" && r.Method == http.MethodPost:
			if mainWin != nil {
				revealMain()
			}
			w.WriteHeader(http.StatusNoContent)
			return
		case r.URL.Path == "/api/window/show-main" && r.Method == http.MethodPost:
			openMainWindow(r.URL.Query().Get("tab"))
			w.WriteHeader(http.StatusNoContent)
			return
		case r.URL.Path == "/api/popover/height" && r.Method == http.MethodPost:
			var payload struct {
				Height int `json:"height"`
			}
			if json.NewDecoder(r.Body).Decode(&payload) == nil && payload.Height >= 220 && payload.Height <= 680 {
				fitMu.Lock()
				if popWin != nil && payload.Height != popH {
					popH = payload.Height
					popWin.SetSize(336, payload.Height)
				}
				fitMu.Unlock()
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		staticServer.ServeHTTP(w, r)
	})

	// Optional headless HTTP server mode for automated UI inspection & screenshots
	if serveHTTP != "" {
		log.Printf("Vane headless HTTP console listening on http://%s", serveHTTP)
		if err := http.ListenAndServe(serveHTTP, rootHandler); err != nil {
			log.Fatalf("headless serve: %v", err)
		}
		return
	}

	appOpts := application.Options{
		Name:        "Vane",
		Description: "Calm, observable network routing console powered by sing-box",
		Assets: application.AssetOptions{
			Handler:        rootHandler,
			DisableLogging: true,
		},
		OnShutdown: stopEmbedded,
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	}
	if !demoMode {
		appOpts.SingleInstance = &application.SingleInstanceOptions{
			UniqueID: "com.abcdlsj.vane",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if deepLink := extractDeepLinkArgs(data.Args); deepLink != "" && accSvc.HandleDeepLink(ctx, deepLink) {
					openMainWindow("settings")
					return
				}
				openMainWindow("")
			},
		}
	}
	app := application.New(appOpts)
	appRef = app

	bgColor := application.NewRGB(0xFF, 0xFF, 0xFF)
	if embedded != nil && embedded.GetPreferences().Theme == "dark" {
		bgColor = application.NewRGB(0x14, 0x14, 0x16)
	}

	mainWin = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Vane",
		Width:            1180,
		Height:           760,
		MinWidth:         940,
		MinHeight:        620,
		Hidden:           true, // Revealed on first frontend paint to avoid blank-white flash
		BackgroundColour: bgColor,
		URL:              "/",
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHidden,
			Backdrop: application.MacBackdropNormal,
			CollectionBehavior: application.MacWindowCollectionBehaviorMoveToActiveSpace |
				application.MacWindowCollectionBehaviorManaged |
				application.MacWindowCollectionBehaviorFullScreenPrimary |
				application.MacWindowCollectionBehaviorParticipatesInCycle,
		},
	})
	ensureWebView = attachNativeWebViewConfig(app, mainWin)

	// Guaranteed fallback reveal in case frontend ready ping takes > 400ms
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		time.AfterFunc(400*time.Millisecond, revealMain)
	})

	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		mainWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
			mainWin.Hide()
			e.Cancel()
		})
	}

	popWin = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:           "Vane",
		Width:           336,
		Height:          popH,
		Frameless:       true,
		Hidden:          true,
		AlwaysOnTop:     true,
		DisableResize:   true,
		HideOnEscape:    true,
		HideOnFocusLost: true,
		URL:             "/#/popover",
		Mac: application.MacWindow{
			// Use a non-activating floating NSPanel so the menubar popover appears
			// directly above macOS native fullscreen Spaces (e.g. fullscreen Chrome)
			// without switching Spaces or getting trapped on the Desktop Space.
			WindowClass: application.MacWindowClassPanel,
			PanelPreferences: application.MacPanelPreferences{
				NonActivating: true,
				FloatingPanel: true,
			},
			WindowLevel: application.MacWindowLevelPopUpMenu,
			// Deliberately omit Stationary: combining Stationary + CanJoinAllSpaces on an
			// ordered-out window causes SkyLight to pin its CGWindowID to a stale Space.
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary |
				application.MacWindowCollectionBehaviorIgnoresCycle,
		},
		Windows: application.WindowsWindow{
			HiddenOnTaskbar: true,
		},
	})
	popWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		popWin.Hide()
		e.Cancel()
	})
	attachNativeWebViewConfig(app, popWin)

	tr := app.SystemTray.New()
	if runtime.GOOS == "darwin" {
		tr.SetTemplateIcon(trayTemplateIcon)
	} else {
		tr.SetIcon(trayColorIcon)
	}
	tr.SetTooltip("Vane")
	tr.AttachWindow(popWin).WindowOffset(6)

	menu := app.NewMenu()
	menu.Add("Open Vane Console").OnClick(func(*application.Context) {
		openMainWindow("")
	})
	menu.Add("Run Benchmark").OnClick(func(*application.Context) {
		emb, cli, _, _ := getBackend()
		if emb != nil {
			go func() {
				_ = emb.Benchmark(ctx, "")
				updateTrayLabel()
			}()
		} else if cli != nil {
			go func() {
				var out map[string]any
				_ = cli.Post(ctx, "/v1/bench", map[string]string{"target": ""}, &out)
				updateTrayLabel()
			}()
		}
	})
	menu.Add("Check for Updates…").OnClick(func(*application.Context) {
		go upd.CheckManual(ctx)
		openMainWindow("")
	})
	menu.AddSeparator()
	menu.Add("Quit Vane").OnClick(func(*application.Context) {
		stopEmbedded()
		app.Quit()
	})
	tr.SetMenu(menu)

	trayMu.Lock()
	tray = tr
	trayMu.Unlock()
	updateTrayLabel()

	// Periodically refresh tray icon (speed mode on embedded, or any state on external vaned)
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				emb, _, _, isExt := getBackend()
				if isExt || (emb != nil && emb.GetPreferences().MenuBar == "speed") {
					updateTrayLabel()
				}
			}
		}
	}()

	app.Event.OnApplicationEvent(events.Mac.ApplicationDidFinishLaunching, func(*application.ApplicationEvent) {
		go updateTrayLabel()
	})
	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		showAndActivateWindow(mainWin, ensureWebView, 120*time.Millisecond)
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationLaunchedWithUrl, func(e *application.ApplicationEvent) {
		if e != nil && e.Context() != nil {
			if accSvc.HandleDeepLink(ctx, e.Context().URL()) {
				openMainWindow("settings")
			}
		}
	})

	if err := app.Run(); err != nil {
		log.Fatalf("run app: %v", err)
	}
}

// fmtCompactRate formats a byte rate as at most three significant characters
// plus a unit ("512B", "1.0K", "99.9K", "420K", "5.8M"). The menu bar speed
// readout reserves a fixed slot for this shape, so the status item never
// changes width as traffic fluctuates.
func fmtCompactRate(bps int64) string {
	if bps < 1000 {
		return fmt.Sprintf("%dB", max(int64(0), bps))
	}
	v := float64(bps) / 1024.0
	for _, unit := range []string{"K", "M", "G"} {
		if v < 99.95 {
			return fmt.Sprintf("%.1f%s", v, unit)
		}
		if v < 999.5 {
			return fmt.Sprintf("%.0f%s", v, unit)
		}
		v /= 1024.0
	}
	return "999G"
}

func newIPCProxyHandler(cli *ipc.Client) http.Handler {
	if strings.HasPrefix(cli.Endpoint(), "tcp://") {
		u, _ := url.Parse("http://" + strings.TrimPrefix(cli.Endpoint(), "tcp://"))
		return httputil.NewSingleHostReverseProxy(u)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		caller := ipc.SanitizeClientName(r.Header.Get(ipc.ClientHeader))
		if caller == "" {
			caller = "desktop-proxy"
		}
		pctx := ipc.WithClient(r.Context(), caller)
		var out json.RawMessage
		var err error
		switch r.Method {
		case http.MethodGet:
			err = cli.Get(pctx, r.URL.RequestURI(), &out)
		case http.MethodPost:
			err = cli.Post(pctx, r.URL.RequestURI(), json.RawMessage(body), &out)
		case http.MethodPut:
			err = cli.Put(pctx, r.URL.RequestURI(), json.RawMessage(body), &out)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(out)
	})
}
