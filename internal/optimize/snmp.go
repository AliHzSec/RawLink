package optimize

import "github.com/xtaci/kcp-go/v5"

// snmpCounters is a snapshot of the process-global KCP counters relevant to
// loss estimation. Because optimize runs as its own process on a dedicated
// port, these counters reflect only the diagnostic traffic.
type snmpCounters struct {
	OutSegs     uint64
	RetransSegs uint64
	LostSegs    uint64
	InSegs      uint64
}

func snmpSnapshot() snmpCounters {
	s := kcp.DefaultSnmp.Copy()
	return snmpCounters{
		OutSegs:     s.OutSegs,
		RetransSegs: s.RetransSegs,
		LostSegs:    s.LostSegs,
		InSegs:      s.InSegs,
	}
}

// retransPctSince returns the retransmitted-segment rate accumulated between an
// earlier snapshot and this one, as a percentage of segments sent in that
// window. It is a proxy for path loss, since KCP masks loss via retransmission.
func (now snmpCounters) retransPctSince(before snmpCounters) float64 {
	out := now.OutSegs - before.OutSegs
	if out == 0 {
		return 0
	}
	return float64(now.RetransSegs-before.RetransSegs) / float64(out) * 100
}
