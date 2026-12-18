package optimize

// scoreResults assigns each successful combo a 0–100 score from normalized
// throughput, RTT, jitter, loss, and retransmission metrics. Combos that
// errored keep a zero score.
func scoreResults(results []ComboResult) {
	var maxUp, maxDown, maxRTT, maxJit, maxRetrans float64
	for i := range results {
		r := &results[i]
		if r.Err != "" {
			continue
		}
		maxUp = max(maxUp, r.UploadMbps)
		maxDown = max(maxDown, r.DownloadMbps)
		maxRTT = max(maxRTT, r.RTT.AvgMs)
		maxJit = max(maxJit, r.RTT.JitterMs)
		maxRetrans = max(maxRetrans, r.RetransPct)
	}

	for i := range results {
		r := &results[i]
		if r.Err != "" {
			r.Score = 0
			continue
		}
		tp := 0.0
		if maxUp > 0 {
			tp += r.UploadMbps / maxUp
		}
		if maxDown > 0 {
			tp += r.DownloadMbps / maxDown
		}
		tp /= 2

		rtt := 1.0
		if maxRTT > 0 {
			rtt = 1 - r.RTT.AvgMs/maxRTT
		}
		jit := 1.0
		if maxJit > 0 {
			jit = 1 - r.RTT.JitterMs/maxJit
		}
		loss := 1 - r.RTT.LossPct/100
		retr := 1.0
		if maxRetrans > 0 {
			retr = 1 - r.RetransPct/maxRetrans
		}

		r.Score = 100 * (0.45*tp + 0.20*rtt + 0.10*jit + 0.15*loss + 0.10*retr)
	}
}

// bestByMode returns the highest-scoring successful combo per tunnel mode.
func bestByMode(results []ComboResult) map[string]ComboResult {
	best := map[string]ComboResult{}
	for _, r := range results {
		if r.Err != "" {
			continue
		}
		cur, ok := best[r.Combo.Mode]
		if !ok || r.Score > cur.Score {
			best[r.Combo.Mode] = r
		}
	}
	return best
}

// bestOverall returns the single highest-scoring successful combo.
func bestOverall(results []ComboResult) *ComboResult {
	var best *ComboResult
	for i := range results {
		r := &results[i]
		if r.Err != "" {
			continue
		}
		if best == nil || r.Score > best.Score {
			best = r
		}
	}
	return best
}
