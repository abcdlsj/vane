// Command desktop is the cross-platform Wails v3 desktop console and
// Menubar / System Tray shell for Vane (macOS & Windows).
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"runtime"
	"strings"
	"sync"

	"github.com/abcdlsj/vane/frontend"
	"github.com/abcdlsj/vane/internal/daemon"
	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

var version = "0.1.0"

//go:embed assets/tray-template@2x.png
var trayTemplateIcon []byte

//go:embed assets/tray-color.png
var trayColorIcon []byte

func main() {
	var (
		dataDir    string
		endpoint   string
		singBoxBin string
		serveHTTP  string
	)
	flag.StringVar(&dataDir, "data-dir", "", "Directory for Vane config and SQLite state")
	flag.StringVar(&endpoint, "socket", ipc.DefaultEndpoint(), "Daemon IPC endpoint")
	flag.StringVar(&singBoxBin, "sing-box", "", "Optional path to sing-box binary (omit for safe isolated mode)")
	flag.StringVar(&serveHTTP, "serve-http", "", "Optional loopback HTTP address (e.g. 127.0.0.1:19198) to serve UI headlessly without opening native window")
	flag.Parse()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Check if an external vaned daemon is already running; if not, boot an
	// embedded daemon and also expose the local IPC socket for the `vane` CLI.
	var (
		embedded   *daemon.Daemon
		apiHandler http.Handler
		tray       *application.SystemTray
		trayMu     sync.Mutex
	)

	updateTrayLabel := func() {
		trayMu.Lock()
		tr := tray
		trayMu.Unlock()
		if tr == nil || embedded == nil {
			return
		}
		snap := embedded.Snapshot()
		for _, g := range snap.Groups {
			if g.Tag == "PROXY" {
				label := g.Selected
				for _, n := range snap.Nodes {
					if n.Tag == g.Selected {
						if n.RTTMs > 0 {
							label = fmt.Sprintf("%s %dms", n.Region, n.RTTMs)
						} else {
							label = fmt.Sprintf("%s !", n.Region)
						}
						break
					}
				}
				if runtime.GOOS == "darwin" {
					tr.SetLabel(label)
				}
				tr.SetTooltip(fmt.Sprintf("Vane · %s · %s", snap.SceneName, label))
				break
			}
		}
	}

	probeClient := ipc.NewClient(endpoint)
	var pingOut map[string]any
	if err := probeClient.Get(ctx, "/v1/status", &pingOut); err == nil {
		log.Printf("connected to external vaned at %s", endpoint)
		apiHandler = newIPCProxyHandler(probeClient)
	} else {
		d, err := daemon.New(daemon.Options{
			DataDir:    dataDir,
			Endpoint:   endpoint,
			SingBoxBin: singBoxBin,
			OnChange: func(_ string) {
				go updateTrayLabel()
			},
		})
		if err != nil {
			log.Fatalf("init embedded daemon: %v", err)
		}
		if err := d.Start(ctx); err != nil {
			log.Fatalf("start embedded daemon: %v", err)
		}
		embedded = d
		apiHandler = d.Handler()
		log.Printf("started embedded vaned on %s", endpoint)
	}
	defer func() {
		if embedded != nil {
			_ = embedded.Stop()
		}
	}()

	distFS, err := fs.Sub(frontend.Dist, "dist")
	if err != nil {
		log.Fatalf("embed frontend/dist: %v", err)
	}
	staticServer := http.FileServer(http.FS(distFS))

	var (
		mainWin *application.WebviewWindow
		popWin  *application.WebviewWindow
		fitMu   sync.Mutex
		popH    = 500
	)

	rootHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/v1/"):
			r2 := r.Clone(r.Context())
			r2.URL.Path = strings.TrimPrefix(r.URL.Path, "/api")
			apiHandler.ServeHTTP(w, r2)
			return
		case r.URL.Path == "/api/window/show-main" && r.Method == http.MethodPost:
			tab := r.URL.Query().Get("tab")
			if popWin != nil {
				popWin.Hide()
			}
			if mainWin != nil {
				if tab != "" {
					mainWin.ExecJS(fmt.Sprintf("window.location.hash = '#/%s';", tab))
				}
				mainWin.Show()
				mainWin.Focus()
			}
			w.WriteHeader(http.StatusNoContent)
			return
		case r.URL.Path == "/api/popover/height" && r.Method == http.MethodPost:
			var payload struct {
				Height int `json:"height"`
			}
			if json.NewDecoder(r.Body).Decode(&payload) == nil && payload.Height >= 260 && payload.Height <= 680 {
				fitMu.Lock()
				if popWin != nil && payload.Height != popH {
					popH = payload.Height
					popWin.SetSize(356, payload.Height)
				}
				fitMu.Unlock()
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		staticServer.ServeHTTP(w, r)
	})

	// Optional headless HTTP server mode for automated UI inspection & verification
	if serveHTTP != "" {
		log.Printf("Vane headless HTTP console listening on http://%s", serveHTTP)
		if err := http.ListenAndServe(serveHTTP, rootHandler); err != nil {
			log.Fatalf("headless serve: %v", err)
		}
		return
	}

	app := application.New(application.Options{
		Name:        "Vane",
		Description: "Calm, observable network routing console powered by sing-box",
		Assets: application.AssetOptions{
			Handler:        rootHandler,
			DisableLogging: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})

	mainWin = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Vane",
		Width:            1180,
		Height:           760,
		MinWidth:         940,
		MinHeight:        620,
		BackgroundColour: application.NewRGB(0xFF, 0xFF, 0xFF),
		URL:              "/",
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHidden,
			Backdrop: application.MacBackdropNormal,
		},
	})

	if runtime.GOOS == "darwin" {
		mainWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
			mainWin.Hide()
			e.Cancel()
		})
	}

	popWin = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:           "Vane",
		Width:           356,
		Height:          popH,
		Frameless:       true,
		Hidden:          true,
		AlwaysOnTop:     true,
		DisableResize:   true,
		HideOnEscape:    true,
		HideOnFocusLost: true,
		URL:             "/#/popover",
		Mac: application.MacWindow{
			WindowLevel: application.MacWindowLevelPopUpMenu,
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary |
				application.MacWindowCollectionBehaviorStationary |
				application.MacWindowCollectionBehaviorIgnoresCycle,
		},
	})
	popWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		popWin.Hide()
		e.Cancel()
	})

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
		popWin.Hide()
		mainWin.Show()
		mainWin.Focus()
	})
	menu.Add("Run Same-Window Benchmark").OnClick(func(*application.Context) {
		if embedded != nil {
			go func() {
				_ = embedded.Benchmark(ctx, "")
				updateTrayLabel()
			}()
		}
	})
	menu.AddSeparator()
	menu.Add("Quit Vane").OnClick(func(*application.Context) {
		app.Quit()
	})
	tr.SetMenu(menu)

	trayMu.Lock()
	tray = tr
	trayMu.Unlock()
	updateTrayLabel()

	app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) {
		mainWin.Show()
		mainWin.Focus()
	})

	if err := app.Run(); err != nil {
		log.Fatalf("run app: %v", err)
	}
}

func newIPCProxyHandler(cli *ipc.Client) http.Handler {
	if strings.HasPrefix(cli.Endpoint(), "tcp://") {
		u, _ := url.Parse("http://" + strings.TrimPrefix(cli.Endpoint(), "tcp://"))
		return httputil.NewSingleHostReverseProxy(u)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var out json.RawMessage
		var err error
		switch r.Method {
		case http.MethodGet:
			err = cli.Get(r.Context(), r.URL.RequestURI(), &out)
		case http.MethodPost:
			err = cli.Post(r.Context(), r.URL.RequestURI(), json.RawMessage(body), &out)
		case http.MethodPut:
			err = cli.Put(r.Context(), r.URL.RequestURI(), json.RawMessage(body), &out)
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
