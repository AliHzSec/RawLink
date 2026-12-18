package optimize

import (
	"testing"
	"time"

	"github.com/AliHzSec/rawlink/internal/conf"
)

func TestRTTStats(t *testing.T) {
	s := rttStats([]time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond}, 4)
	if s.Sent != 4 || s.Received != 3 {
		t.Fatalf("sent/received = %d/%d, want 4/3", s.Sent, s.Received)
	}
	if s.LossPct != 25 {
		t.Fatalf("loss = %v, want 25", s.LossPct)
	}
	if s.MinMs != 10 || s.MaxMs != 30 || s.AvgMs != 20 {
		t.Fatalf("min/avg/max = %v/%v/%v, want 10/20/30", s.MinMs, s.AvgMs, s.MaxMs)
	}
	if s.JitterMs != 10 {
		t.Fatalf("jitter = %v, want 10", s.JitterMs)
	}
}

func TestRTTStatsEmpty(t *testing.T) {
	s := rttStats(nil, 5)
	if s.Received != 0 || s.LossPct != 100 {
		t.Fatalf("empty stats = %+v, want received 0 loss 100", s)
	}
}

func TestMbps(t *testing.T) {
	if got := mbps(1_000_000, time.Second); got != 8 {
		t.Fatalf("mbps = %v, want 8", got)
	}
	if got := mbps(100, 0); got != 0 {
		t.Fatalf("mbps with zero duration = %v, want 0", got)
	}
}

func TestBuildCombos(t *testing.T) {
	combos := buildCombos([]Mode{ModeNormal, ModeReverse})
	if len(combos) != 2*len(kcpVariants) {
		t.Fatalf("combos = %d, want %d", len(combos), 2*len(kcpVariants))
	}
}

func TestApplyKCP(t *testing.T) {
	base := conf.KCP{Mode: "fast", Sndwnd: 1, Rcvwnd: 2, MTU: 1350, Dshard: 0, Pshard: 0, Key: "secret"}
	c := Combo{KMode: "fast2", Sndwnd: 512, Rcvwnd: 2048, MTU: 1200, Dshard: 10, Pshard: 3}
	k := c.applyKCP(base)
	if k.Mode != "fast2" || k.Sndwnd != 512 || k.Rcvwnd != 2048 || k.MTU != 1200 || k.Dshard != 10 || k.Pshard != 3 {
		t.Fatalf("applyKCP did not override: %+v", k)
	}
	if k.Key != "secret" {
		t.Fatalf("applyKCP dropped base Key, got %q", k.Key)
	}
}

func TestScoreAndBest(t *testing.T) {
	results := []ComboResult{
		{Combo: Combo{Mode: "normal", Label: "slow"}, UploadMbps: 10, DownloadMbps: 10, RTT: RTTStats{AvgMs: 100, Received: 1}, RetransPct: 5},
		{Combo: Combo{Mode: "normal", Label: "fast"}, UploadMbps: 100, DownloadMbps: 100, RTT: RTTStats{AvgMs: 10, Received: 1}, RetransPct: 0},
		{Combo: Combo{Mode: "reverse", Label: "err"}, Err: "boom"},
	}
	scoreResults(results)
	best := bestOverall(results)
	if best == nil || best.Combo.Label != "fast" {
		t.Fatalf("bestOverall = %+v, want label 'fast'", best)
	}
	if results[2].Score != 0 {
		t.Fatalf("errored combo score = %v, want 0", results[2].Score)
	}
	byMode := bestByMode(results)
	if _, ok := byMode["reverse"]; ok {
		t.Fatalf("errored-only mode should have no best")
	}
}

func TestConfigSnippet(t *testing.T) {
	r := &Report{
		Cfg:  &conf.Conf{Transport: conf.Transport{Conn: 4}},
		Best: &ComboResult{Combo: Combo{Mode: "reverse", KMode: "fast2", Sndwnd: 256, Rcvwnd: 1024, MTU: 1350, Dshard: 10, Pshard: 3}},
	}
	snip := r.configSnippet()
	for _, want := range []string{"reverse: true", "mode: fast2", "conn: 4", "mtu: 1350", "dshard: 10"} {
		if !contains(snip, want) {
			t.Fatalf("config snippet missing %q:\n%s", want, snip)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
