package optimize

import (
	"fmt"
	"os"
	"strings"

	"github.com/AliHzSec/rawlink/internal/conf"
	"github.com/AliHzSec/rawlink/internal/flog"
)

type Report struct {
	Cfg        *conf.Conf
	Opts       *Options
	Local      SysInfo
	Remote     SysInfo
	Results    []ComboResult
	BestByMode map[string]ComboResult
	Best       *ComboResult
}

func buildReport(cfg *conf.Conf, o *Options, local, remote SysInfo, results []ComboResult) *Report {
	scoreResults(results)
	return &Report{
		Cfg:        cfg,
		Opts:       o,
		Local:      local,
		Remote:     remote,
		Results:    results,
		BestByMode: bestByMode(results),
		Best:       bestOverall(results),
	}
}

func emitReport(o *Options, rep *Report) error {
	text := rep.render()
	if o.Output == "" {
		fmt.Print(text)
	} else {
		if err := os.WriteFile(o.Output, []byte(text), 0o644); err != nil {
			return fmt.Errorf("write report: %w", err)
		}
		flog.Infof("optimize: report written to %s", o.Output)
	}

	if o.WriteConfig != "" {
		if rep.Best == nil {
			return fmt.Errorf("no successful measurement; nothing to write to %s", o.WriteConfig)
		}
		if err := os.WriteFile(o.WriteConfig, []byte(rep.configSnippet()), 0o644); err != nil {
			return fmt.Errorf("write config: %w", err)
		}
		flog.Infof("optimize: recommended transport config written to %s", o.WriteConfig)
	}
	return nil
}

func (r *Report) render() string {
	var b strings.Builder
	fmt.Fprintln(&b, "========================================================")
	fmt.Fprintln(&b, " rawlink optimize report")
	fmt.Fprintln(&b, "========================================================")

	fmt.Fprintln(&b, "\n-- System (local) --")
	writeSysInfo(&b, r.Local)
	fmt.Fprintln(&b, "\n-- System (peer) --")
	if r.Remote.OS == "" {
		fmt.Fprintln(&b, "  (unavailable)")
	} else {
		writeSysInfo(&b, r.Remote)
	}

	fmt.Fprintln(&b, "\n-- Measurements --")
	fmt.Fprintf(&b, "  %-8s %-14s %8s %8s %8s %8s %8s %8s %7s\n",
		"mode", "profile", "up Mbps", "dn Mbps", "rtt ms", "jit ms", "loss %", "retr %", "score")
	for _, res := range r.Results {
		if res.Err != "" {
			fmt.Fprintf(&b, "  %-8s %-14s  ERROR: %s\n", res.Combo.Mode, res.Combo.Label, res.Err)
			continue
		}
		fmt.Fprintf(&b, "  %-8s %-14s %8.1f %8.1f %8.1f %8.1f %8.1f %8.2f %7.1f\n",
			res.Combo.Mode, res.Combo.Label,
			res.UploadMbps, res.DownloadMbps,
			res.RTT.AvgMs, res.RTT.JitterMs, res.RTT.LossPct, res.RetransPct, res.Score)
	}

	fmt.Fprintln(&b, "\n-- Recommendation --")
	if r.Best == nil {
		fmt.Fprintln(&b, "  No combo completed successfully; cannot recommend a configuration.")
		fmt.Fprintln(&b, "  Check that both ends ran `rawlink optimize`, the diagnostic port is open,")
		fmt.Fprintln(&b, "  and the base config's network/encryption settings match.")
		return b.String()
	}

	best := r.Best
	fmt.Fprintf(&b, "  Recommended mode:       %s\n", best.Combo.Mode)
	fmt.Fprintf(&b, "  Recommended transport:  kcp\n")
	fmt.Fprintf(&b, "  Recommended KCP mode:   %s\n", best.Combo.KMode)
	fmt.Fprintf(&b, "  Recommended MTU:        %d\n", best.Combo.MTU)
	fmt.Fprintf(&b, "  Send/recv window:       %d / %d\n", best.Combo.Sndwnd, best.Combo.Rcvwnd)
	fmt.Fprintf(&b, "  FEC (dshard/pshard):    %d / %d\n", best.Combo.Dshard, best.Combo.Pshard)
	fmt.Fprintf(&b, "  Measured: up %.1f Mbps, down %.1f Mbps, rtt %.1f ms, jitter %.1f ms, retrans %.2f%%\n",
		best.UploadMbps, best.DownloadMbps, best.RTT.AvgMs, best.RTT.JitterMs, best.RetransPct)

	fmt.Fprintln(&b, "\n  Rationale:")
	fmt.Fprintf(&b, "    - %s had the best combined score (throughput 45%%, RTT 20%%, loss 15%%, jitter 10%%, retrans 10%%).\n", best.Combo.Label)
	if best.Combo.Dshard > 0 {
		fmt.Fprintln(&b, "    - FEC helped, which indicates a lossy path; the parity overhead paid off.")
	} else {
		fmt.Fprintln(&b, "    - FEC did not help here; the path is clean enough that parity overhead only cost throughput.")
	}
	if best.Combo.MTU < 1350 {
		fmt.Fprintln(&b, "    - A smaller MTU scored best, suggesting fragmentation on the path at larger sizes.")
	}

	if len(r.BestByMode) > 1 {
		fmt.Fprintln(&b, "\n  Best per mode:")
		for _, m := range []string{string(ModeNormal), string(ModeReverse)} {
			if res, ok := r.BestByMode[m]; ok {
				fmt.Fprintf(&b, "    - %-7s %s (score %.1f, down %.1f Mbps)\n", m, res.Combo.Label, res.Score, res.DownloadMbps)
			}
		}
	}

	fmt.Fprintln(&b, "\n-- Confidence & limitations --")
	fmt.Fprintf(&b, "  Confidence: %s\n", r.confidence())
	fmt.Fprintln(&b, "  - Results are a point-in-time snapshot; re-run at representative times of day.")
	fmt.Fprintln(&b, "  - Loss is inferred from KCP retransmissions, not raw packet loss.")
	fmt.Fprintln(&b, "  - MTU is chosen empirically from the tested values, not via path-MTU discovery.")
	fmt.Fprintln(&b, "  - Throughput reflects a dedicated diagnostic session; the live tunnel may differ under load.")

	fmt.Fprintln(&b, "\n-- Suggested config (merge into your config.yaml) --")
	fmt.Fprint(&b, r.configSnippet())
	return b.String()
}

func writeSysInfo(b *strings.Builder, si SysInfo) {
	fmt.Fprintf(b, "  host=%s os=%s/%s cpu=%d\n", nz(si.Hostname), si.OS, si.Arch, si.NumCPU)
	fmt.Fprintf(b, "  mem total=%s avail=%s\n", mbStr(si.MemTotalMB), mbStr(si.MemAvailMB))
	fmt.Fprintf(b, "  fd_limit=%s rmem_max=%s wmem_max=%s\n", uStr(si.FDLimit), mbStr(si.RmemMaxMB), mbStr(si.WmemMaxMB))
	fmt.Fprintf(b, "  iface=%s mtu=%s txqueuelen=%s\n", nz(si.Iface), iStr(si.IfaceMTU), iStr(si.TxQueueLen))
}

func (r *Report) configSnippet() string {
	best := r.Best
	if best == nil {
		return ""
	}
	var b strings.Builder
	if best.Combo.Mode == string(ModeReverse) {
		fmt.Fprintln(&b, "reverse: true")
	} else {
		fmt.Fprintln(&b, "reverse: false")
	}
	fmt.Fprintln(&b, "transport:")
	fmt.Fprintln(&b, "  protocol: kcp")
	fmt.Fprintf(&b, "  conn: %d\n", r.Cfg.Transport.Conn)
	fmt.Fprintln(&b, "  kcp:")
	fmt.Fprintf(&b, "    mode: %s\n", best.Combo.KMode)
	fmt.Fprintf(&b, "    sndwnd: %d\n", best.Combo.Sndwnd)
	fmt.Fprintf(&b, "    rcvwnd: %d\n", best.Combo.Rcvwnd)
	fmt.Fprintf(&b, "    mtu: %d\n", best.Combo.MTU)
	fmt.Fprintf(&b, "    dshard: %d\n", best.Combo.Dshard)
	fmt.Fprintf(&b, "    pshard: %d\n", best.Combo.Pshard)
	return b.String()
}

func (r *Report) confidence() string {
	if r.Best == nil {
		return "none"
	}
	ok := 0
	for _, res := range r.Results {
		if res.Err == "" {
			ok++
		}
	}
	switch {
	case ok >= len(r.Results)*3/4 && r.Best.RTT.LossPct < 2 && r.Best.RTT.Received > 0:
		return "high"
	case ok >= len(r.Results)/2:
		return "medium"
	default:
		return "low"
	}
}

func nz(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func uStr(v uint64) string {
	if v == 0 {
		return "unknown"
	}
	return fmt.Sprintf("%d", v)
}

func mbStr(v uint64) string {
	if v == 0 {
		return "unknown"
	}
	return fmt.Sprintf("%dMB", v)
}

func iStr(v int) string {
	if v == 0 {
		return "unknown"
	}
	return fmt.Sprintf("%d", v)
}
