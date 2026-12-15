// Command vane is the human- and agent-friendly CLI for Vane.
// Every command supports `--json` for deterministic machine parsing.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/abcdlsj/vane/internal/config"
	"github.com/abcdlsj/vane/internal/ipc"
	"github.com/abcdlsj/vane/internal/model"
	"github.com/spf13/cobra"
)

var version = "0.1.0"

func main() {
	var (
		endpoint string
		asJSON   bool
	)

	root := &cobra.Command{
		Use:     "vane",
		Short:   "Observable sing-box routing CLI for humans and coding agents",
		Version: version,
		SilenceUsage: true,
	}
	root.PersistentFlags().StringVar(&endpoint, "socket", ipc.DefaultEndpoint(), "Daemon IPC endpoint (unix://... or tcp://...)")
	root.PersistentFlags().BoolVar(&asJSON, "json", false, "Emit strict JSON output")

	client := func() *ipc.Client { return ipc.NewClient(endpoint).SetClientName("cli") }

	// ── vane status ──
	root.AddCommand(&cobra.Command{
		Use:   "status",
		Short: "Show active scene, interfaces, policy groups, and exit health",
		RunE: func(cmd *cobra.Command, _ []string) error {
			var snap model.TopologySnapshot
			if err := client().Get(cmd.Context(), "/v1/status", &snap); err != nil {
				return err
			}
			if asJSON {
				return printJSON(snap)
			}
			tunState := fmt.Sprintf("%v", snap.TUNEnabled)
			if snap.TUNEnabled && !snap.TUNActive {
				tunState = "true (INACTIVE)"
			}
			fmt.Printf("Vane rev #%d  |  Scene: %s (%s)  |  Mode: %s  |  TUN: %s (%s)\n\n",
				snap.Revision, snap.SceneName, snap.ActiveScene, snap.Mode, tunState, snap.TUNAddress)
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "GROUP\tTYPE\tSELECTED\tRTT\tHEALTH")
			for _, g := range snap.Groups {
				rtt := "-"
				if g.RTTMs > 0 {
					rtt = fmt.Sprintf("%dms", g.RTTMs)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", g.Tag, g.Type, g.Selected, rtt, g.Health)
			}
			_ = tw.Flush()
			if len(snap.Alerts) > 0 {
				fmt.Println("\nAlerts:")
				for _, a := range snap.Alerts {
					fmt.Printf("  [%s] %s — %s\n", strings.ToUpper(string(a.Severity)), a.Title, a.Detail)
				}
			}
			return nil
		},
	})

	// ── vane doctor ──
	root.AddCommand(&cobra.Command{
		Use:   "doctor",
		Short: "Run a complete one-shot diagnostic snapshot (invariants + same-window benchmark + events)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			var rep model.DoctorReport
			if err := client().Get(cmd.Context(), "/v1/doctor", &rep); err != nil {
				return err
			}
			if asJSON {
				return printJSON(rep)
			}
			fmt.Printf("Doctor overall: %s  |  Scene: %s  |  Rev #%d\n\n", strings.ToUpper(string(rep.Overall)), rep.Snapshot.SceneName, rep.Snapshot.Revision)
			fmt.Println("Invariants:")
			for _, c := range rep.Checks {
				mark := "PASS"
				if !c.Passed {
					mark = "FAIL"
				}
				fmt.Printf("  [%s] %-26s %s\n", mark, c.Name, c.Message)
			}
			fmt.Println("\nSame-Window Exit Benchmarks:")
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NODE\tREGION\tTYPE\tRTT\tJITTER\tHEALTH\tQOS")
			for _, b := range rep.Benchmarks {
				rtt := "timeout"
				if b.RTTMs > 0 {
					rtt = fmt.Sprintf("%dms", b.RTTMs)
				}
				qos := "clean"
				if b.QoSSuspect {
					qos = "suspect"
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%dms\t%s\t%s\n", b.Tag, b.Region, b.Type, rtt, b.JitterMs, b.Health, qos)
			}
			_ = tw.Flush()
			return nil
		},
	})

	// ── vane switch <group> <node> ──
	root.AddCommand(&cobra.Command{
		Use:   "switch <group> <node>",
		Short: "Switch a policy group outbound with zero downtime",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var resp map[string]any
			err := client().Post(cmd.Context(), "/v1/switch", map[string]string{
				"group":    args[0],
				"outbound": args[1],
			}, &resp)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(resp)
			}
			fmt.Printf("Switched %s -> %s\n", args[0], args[1])
			return nil
		},
	})

	// ── vane scene <id> ──
	root.AddCommand(&cobra.Command{
		Use:   "scene <scene-id>",
		Short: "Activate a network scene profile (e.g. home, office, public)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var res model.ApplyResult
			if err := client().Post(cmd.Context(), "/v1/scene", map[string]string{"scene_id": args[0]}, &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			fmt.Printf("Activated scene %q (rev #%d, strategy=%s, %dms)\n", args[0], res.Revision, res.Strategy, res.DurationMs)
			return nil
		},
	})

	// ── vane trace <domain> ──
	var liveTrace bool
	traceCmd := &cobra.Command{
		Use:   "trace <domain>",
		Short: "Trace rule matching, DNS, TLS, and TTFB waterfall for a domain",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var tr model.TraceResult
			err := client().Post(cmd.Context(), "/v1/trace", map[string]any{
				"domain": args[0],
				"live":   liveTrace,
			}, &tr)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(tr)
			}
			fmt.Printf("Trace %s\n", tr.Domain)
			fmt.Printf("  Rule:   %s -> %s -> %s (%s)\n", tr.MatchedRule, tr.Group, tr.Exit, tr.ExitRegion)
			fmt.Printf("  DNS:    %s (%s)\n", tr.DNSServer, tr.ResolvedIP)
			if tr.Error != "" {
				fmt.Printf("  Error:  %s\n", tr.Error)
				return nil
			}
			fmt.Printf("  Timing: DNS %dms | TCP %dms | TLS %dms | TTFB %dms | Total %dms (HTTP %d)\n",
				tr.DNSMs, tr.TCPMs, tr.TLSMs, tr.TTFBMs, tr.TotalMs, tr.StatusCode)
			return nil
		},
	}
	traceCmd.Flags().BoolVar(&liveTrace, "live", false, "Perform live network HTTP probe instead of isolated engine trace")
	root.AddCommand(traceCmd)

	// ── vane bench ──
	var benchTarget string
	benchCmd := &cobra.Command{
		Use:   "bench",
		Short: "Benchmark all exit nodes concurrently in the same time window",
		RunE: func(cmd *cobra.Command, _ []string) error {
			var rep model.BenchmarkReport
			if err := client().Post(cmd.Context(), "/v1/bench", map[string]string{"target": benchTarget}, &rep); err != nil {
				return err
			}
			if asJSON {
				return printJSON(rep)
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "NODE\tREGION\tTYPE\tRTT\tTTFB\tJITTER\tHEALTH")
			for _, b := range rep.Results {
				rtt := "timeout"
				if b.RTTMs > 0 {
					rtt = fmt.Sprintf("%dms", b.RTTMs)
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%dms\t%dms\t%s\n", b.Tag, b.Region, b.Type, rtt, b.TTFBMs, b.JitterMs, b.Health)
			}
			_ = tw.Flush()
			return nil
		},
	}
	benchCmd.Flags().StringVar(&benchTarget, "target", "https://www.gstatic.com/generate_204", "Probe target URL")
	root.AddCommand(benchCmd)

	// ── vane config (show | validate | apply | rollback) ──
	cfgCmd := &cobra.Command{Use: "config", Short: "Inspect, validate, apply, and rollback declarative configs"}

	var compiledFlag bool
	cfgShow := &cobra.Command{
		Use:   "show",
		Short: "Print active declarative YAML or compiled sing-box JSON",
		RunE: func(cmd *cobra.Command, _ []string) error {
			var bundle map[string]any
			if err := client().Get(cmd.Context(), "/v1/config", &bundle); err != nil {
				return err
			}
			if asJSON {
				return printJSON(bundle)
			}
			if compiledFlag {
				fmt.Print(bundle["compiled_json"])
			} else {
				fmt.Print(bundle["yaml"])
			}
			return nil
		},
	}
	cfgShow.Flags().BoolVar(&compiledFlag, "compiled", false, "Print compiled sing-box JSON")
	cfgCmd.AddCommand(cfgShow)

	cfgValidate := &cobra.Command{
		Use:   "validate <file.yaml>",
		Short: "Compile a YAML file, run invariant checks, and show diff against active config",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			var val model.ValidateResult
			if err := client().Post(cmd.Context(), "/v1/config/validate", map[string]string{"yaml": string(b)}, &val); err != nil {
				return err
			}
			if asJSON {
				return printJSON(val)
			}
			fmt.Printf("Valid: %v\n", val.Valid)
			for _, inv := range val.Invariants {
				mark := "PASS"
				if !inv.Passed {
					mark = "FAIL"
				}
				fmt.Printf("  [%s] %-26s %s\n", mark, inv.Name, inv.Message)
			}
			if val.Diff != "" {
				fmt.Printf("\nCompiled Diff:\n%s\n", val.Diff)
			}
			if !val.Valid {
				os.Exit(1)
			}
			return nil
		},
	}
	cfgCmd.AddCommand(cfgValidate)

	var (
		dryRun  bool
		comment string
		sceneID string
	)
	cfgApply := &cobra.Command{
		Use:   "apply <file.yaml>",
		Short: "Transactionally apply a YAML config with automatic probe & rollback",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			var res model.ApplyResult
			err = client().Post(cmd.Context(), "/v1/config/apply", model.ApplyRequest{
				YAML:    string(b),
				SceneID: sceneID,
				DryRun:  dryRun,
				Comment: comment,
			}, &res)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			fmt.Printf("Applied: %v  |  RolledBack: %v  |  Rev #%d  |  Strategy: %s (%dms)\n",
				res.Applied, res.RolledBack, res.Revision, res.Strategy, res.DurationMs)
			if res.Error != "" {
				fmt.Printf("Error: %s\n", res.Error)
				os.Exit(1)
			}
			return nil
		},
	}
	cfgApply.Flags().BoolVar(&dryRun, "dry-run", false, "Validate and diff without mutating runtime")
	cfgApply.Flags().StringVar(&comment, "comment", "", "Revision ledger comment")
	cfgApply.Flags().StringVar(&sceneID, "scene", "", "Target scene override")
	cfgCmd.AddCommand(cfgApply)

	cfgRollback := &cobra.Command{
		Use:   "rollback <revision>",
		Short: "Roll back configuration to a previous revision number",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rev, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid revision %q", args[0])
			}
			var res model.ApplyResult
			if err := client().Post(cmd.Context(), "/v1/config/rollback", map[string]int{"revision": rev}, &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			fmt.Printf("Rolled back to rev #%d -> now rev #%d (%dms)\n", rev, res.Revision, res.DurationMs)
			return nil
		},
	}
	cfgCmd.AddCommand(cfgRollback)

	var (
		importOut       string
		importPreferred string
		importApply     bool
		importKeepPorts bool
	)
	cfgImportClash := &cobra.Command{
		Use:   "import-clash <clash-config.yaml>",
		Short: "Convert a Clash/Mihomo YAML config into Vane's declarative schema",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			imported, err := config.ImportClashYAML(string(b), config.ImportClashOptions{
				SafeCoexist:    !importKeepPorts,
				PreferredProxy: importPreferred,
			})
			if err != nil {
				return err
			}
			val := config.Compile(imported, "home", "")
			if !val.Valid {
				return fmt.Errorf("imported config failed invariant checks: %v", val.Errors)
			}
			raw, err := config.MarshalYAML(imported)
			if err != nil {
				return err
			}

			if importApply {
				var res model.ApplyResult
				if err := client().Post(cmd.Context(), "/v1/config/apply", model.ApplyRequest{
					YAML:    raw,
					Comment: "Import from Clash config",
				}, &res); err != nil {
					return err
				}
				if asJSON {
					return printJSON(res)
				}
				fmt.Printf("Imported & applied %d nodes, %d groups (rev #%d)\n", len(imported.Nodes), len(imported.Groups), res.Revision)
				return nil
			}

			if importOut != "" {
				if err := os.MkdirAll(filepath.Dir(importOut), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(importOut, []byte(raw), 0o600); err != nil {
					return err
				}
				if asJSON {
					return printJSON(map[string]any{
						"output": importOut,
						"nodes":  len(imported.Nodes),
						"groups": len(imported.Groups),
						"valid":  val.Valid,
					})
				}
				fmt.Printf("Wrote Vane config (%d nodes, %d groups) to %s\n", len(imported.Nodes), len(imported.Groups), importOut)
				return nil
			}

			if asJSON {
				return printJSON(imported)
			}
			fmt.Print(raw)
			return nil
		},
	}
	cfgImportClash.Flags().StringVarP(&importOut, "out", "o", "", "Write converted Vane YAML to file path")
	cfgImportClash.Flags().StringVar(&importPreferred, "prefer", "", "Preferred default outbound tag for PROXY group")
	cfgImportClash.Flags().BoolVar(&importApply, "apply", false, "Transactionally apply imported config to running daemon")
	cfgImportClash.Flags().BoolVar(&importKeepPorts, "keep-ports", false, "Preserve source Clash ports and TUN enable state (default shifts to safe coexistence)")
	cfgCmd.AddCommand(cfgImportClash)

	root.AddCommand(cfgCmd)

	// ── vane history ──
	var histLimit int
	histCmd := &cobra.Command{
		Use:   "history",
		Short: "List configuration revision ledger",
		RunE: func(cmd *cobra.Command, _ []string) error {
			var revs []model.RevisionRecord
			if err := client().Get(cmd.Context(), fmt.Sprintf("/v1/revisions?limit=%d", histLimit), &revs); err != nil {
				return err
			}
			if asJSON {
				return printJSON(revs)
			}
			tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
			fmt.Fprintln(tw, "REV\tACTIVE\tSCENE\tSTRATEGY\tTIME\tCOMMENT")
			for _, r := range revs {
				act := ""
				if r.Active {
					act = "*"
				}
				fmt.Fprintf(tw, "#%d\t%s\t%s\t%s\t%s\t%s\n", r.Revision, act, r.SceneID, r.Strategy, r.Timestamp.Format("15:04:05"), r.Comment)
			}
			_ = tw.Flush()
			return nil
		},
	}
	histCmd.Flags().IntVar(&histLimit, "limit", 20, "Maximum revisions to display")
	root.AddCommand(histCmd)

	// ── vane events ──
	var (
		evtLimit int
		evtKind  string
	)
	evtCmd := &cobra.Command{
		Use:   "events",
		Short: "Query structured operational events (switch, reload, rollback, interface, qos)",
		RunE: func(cmd *cobra.Command, _ []string) error {
			q := fmt.Sprintf("/v1/events?limit=%d&kind=%s", evtLimit, url.QueryEscape(evtKind))
			var evts []model.EventRecord
			if err := client().Get(cmd.Context(), q, &evts); err != nil {
				return err
			}
			if asJSON {
				return printJSON(evts)
			}
			for _, e := range evts {
				fmt.Printf("%s  [%-5s] %-10s %s\n", e.Timestamp.Format("15:04:05"), strings.ToUpper(e.Level), e.Kind, e.Message)
			}
			return nil
		},
	}
	evtCmd.Flags().IntVar(&evtLimit, "limit", 30, "Maximum events to display")
	evtCmd.Flags().StringVar(&evtKind, "kind", "", "Filter by event kind")
	root.AddCommand(evtCmd)

	// ── vane tun on|off ──
	root.AddCommand(&cobra.Command{
		Use:   "tun <on|off>",
		Short: "Toggle TUN mode transactionally",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			enabled := strings.EqualFold(args[0], "on") || args[0] == "true"
			var res model.ApplyResult
			if err := client().Post(cmd.Context(), "/v1/tun", map[string]bool{"enabled": enabled}, &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			fmt.Printf("TUN=%v (rev #%d, strategy=%s)\n", enabled, res.Revision, res.Strategy)
			return nil
		},
	})

	// ── vane proxy on|off ──
	root.AddCommand(&cobra.Command{
		Use:   "proxy <on|off>",
		Short: "Toggle system proxy mode transactionally",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			enabled := strings.EqualFold(args[0], "on") || args[0] == "true"
			var res model.ApplyResult
			if err := client().Post(cmd.Context(), "/v1/sysproxy", map[string]bool{"enabled": enabled}, &res); err != nil {
				return err
			}
			if asJSON {
				return printJSON(res)
			}
			fmt.Printf("SystemProxy=%v (rev #%d, strategy=%s)\n", enabled, res.Revision, res.Strategy)
			return nil
		},
	})

	if err := root.ExecuteContext(context.Background()); err != nil {
		os.Exit(1)
	}
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
