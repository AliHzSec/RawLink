package optimize

import (
	"math"
	"sort"
	"time"
)

// RTTStats summarizes a set of round-trip-time samples.
type RTTStats struct {
	Sent     int     `json:"sent"`
	Received int     `json:"received"`
	LossPct  float64 `json:"loss_pct"`
	MinMs    float64 `json:"min_ms"`
	AvgMs    float64 `json:"avg_ms"`
	MaxMs    float64 `json:"max_ms"`
	JitterMs float64 `json:"jitter_ms"` // mean absolute difference between consecutive RTTs
	StdevMs  float64 `json:"stdev_ms"`
}

// ComboResult is the measured outcome for one benchmarked combo.
type ComboResult struct {
	Combo        Combo    `json:"combo"`
	RTT          RTTStats `json:"rtt"`
	UploadMbps   float64  `json:"upload_mbps"`
	DownloadMbps float64  `json:"download_mbps"`
	RetransPct   float64  `json:"retrans_pct"` // local KCP retransmission rate (loss proxy)
	Score        float64  `json:"score"`
	Err          string   `json:"err,omitempty"`
}

// rttStats computes summary statistics from ordered RTT samples. sent is the
// number of probes issued; len(samples) is the number that returned in time.
func rttStats(samples []time.Duration, sent int) RTTStats {
	s := RTTStats{Sent: sent, Received: len(samples)}
	if sent > 0 {
		s.LossPct = float64(sent-len(samples)) / float64(sent) * 100
	}
	if len(samples) == 0 {
		return s
	}

	ms := make([]float64, len(samples))
	var sum float64
	for i, d := range samples {
		ms[i] = float64(d.Microseconds()) / 1000.0
		sum += ms[i]
	}
	s.AvgMs = sum / float64(len(ms))

	sorted := append([]float64(nil), ms...)
	sort.Float64s(sorted)
	s.MinMs = sorted[0]
	s.MaxMs = sorted[len(sorted)-1]

	// Jitter: mean absolute difference between consecutive (arrival-order) RTTs.
	if len(ms) > 1 {
		var jsum float64
		for i := 1; i < len(ms); i++ {
			jsum += math.Abs(ms[i] - ms[i-1])
		}
		s.JitterMs = jsum / float64(len(ms)-1)
	}

	var variance float64
	for _, v := range ms {
		d := v - s.AvgMs
		variance += d * d
	}
	s.StdevMs = math.Sqrt(variance / float64(len(ms)))

	return s
}

// mbps converts a byte count over a duration to megabits per second.
func mbps(bytes int64, d time.Duration) float64 {
	if d <= 0 {
		return 0
	}
	return float64(bytes) * 8 / d.Seconds() / 1e6
}
