package optimize

import (
	"context"
	"fmt"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/AliHzSec/rawlink/internal/conf"
	"github.com/AliHzSec/rawlink/internal/flog"
	engine "github.com/AliHzSec/rawlink/internal/optimize"
)

var (
	confPath    string
	diagPort    int
	destination string
	window      time.Duration
	maxMB       int
	rttCount    int
	rttInterval int
	modes       []string
	output      string
	writeConfig string
)

func init() {
	f := Cmd.Flags()
	f.StringVarP(&confPath, "config", "c", "config.yaml", "Path to the base rawlink configuration (network and encryption are reused).")
	f.IntVar(&diagPort, "diag-port", 0, "UDP port for the ephemeral diagnostic session (0 = tunnel port + 1). Must differ from the live tunnel port.")
	f.StringVar(&destination, "destination", "", "Override the diagnostic peer host. Defaults to the configured server address.")
	f.DurationVar(&window, "window", 8*time.Second, "Throughput measurement window per direction per profile.")
	f.IntVar(&maxMB, "max-mb", 64, "Hard cap on bytes transferred per direction per profile, in MB.")
	f.IntVar(&rttCount, "rtt-count", 50, "Number of RTT probes per profile.")
	f.IntVar(&rttInterval, "rtt-interval", 20, "Interval between RTT probes, in milliseconds.")
	f.StringSliceVar(&modes, "modes", []string{"normal", "reverse"}, "Tunnel modes to test: normal, reverse.")
	f.StringVar(&output, "output", "", "Write the report to this file instead of stdout.")
	f.StringVar(&writeConfig, "write-config", "", "Write the recommended transport config to this file (never overwrites your config.yaml automatically).")
}

var Cmd = &cobra.Command{
	Use:   "optimize",
	Short: "Analyze the network and recommend an optimal rawlink configuration",
	Long: "Runs network diagnostics over an ephemeral rawlink transport session on a\n" +
		"dedicated port (it never touches the running tunnel) and recommends tuned\n" +
		"transport/KCP settings. Run it on both ends: the client drives the tests,\n" +
		"the server cooperates. It never modifies your configuration.",
	RunE: run,
}

func run(_ *cobra.Command, _ []string) error {
	cfg, err := conf.LoadFromFile(confPath)
	if err != nil {
		return fmt.Errorf("failed to parse configuration: %w", err)
	}
	flog.SetLevel(cfg.Log.Level)

	port, err := resolveDiagPort(cfg.Network.Port)
	if err != nil {
		return err
	}

	ms, err := parseModes(modes)
	if err != nil {
		return err
	}
	if window <= 0 {
		return fmt.Errorf("window must be positive")
	}
	if rttCount < 1 {
		return fmt.Errorf("rtt-count must be at least 1")
	}

	opts := &engine.Options{
		Config:        cfg,
		DiagPort:      port,
		Peer:          destination,
		Window:        window,
		MaxBytes:      int64(maxMB) * 1024 * 1024,
		RTTCount:      rttCount,
		RTTIntervalMs: rttInterval,
		Modes:         ms,
		Output:        output,
		WriteConfig:   writeConfig,
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	return engine.Run(ctx, opts)
}

func resolveDiagPort(tunnelPort int) (int, error) {
	port := diagPort
	if port == 0 {
		if tunnelPort == 0 {
			return 0, fmt.Errorf("the base config has no fixed tunnel port; pass --diag-port explicitly")
		}
		port = tunnelPort + 1
	}
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("diag-port must be between 1 and 65535")
	}
	if tunnelPort != 0 && port == tunnelPort {
		return 0, fmt.Errorf("diag-port (%d) must differ from the tunnel port (%d)", port, tunnelPort)
	}
	return port, nil
}

func parseModes(in []string) ([]engine.Mode, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("at least one mode is required")
	}
	out := make([]engine.Mode, 0, len(in))
	for _, m := range in {
		switch m {
		case "normal":
			out = append(out, engine.ModeNormal)
		case "reverse":
			out = append(out, engine.ModeReverse)
		default:
			return nil, fmt.Errorf("invalid mode %q (want: normal, reverse)", m)
		}
	}
	return out, nil
}
