package optimize

import "github.com/AliHzSec/rawlink/internal/conf"

// Combo is one (tunnel mode × KCP profile) candidate to benchmark. Both ends
// must apply identical KCP parameters for a session, so the full set travels in
// the Plan and both sides build their conf.KCP from the same Combo.
type Combo struct {
	Label  string `json:"label"`
	Mode   string `json:"mode"` // "normal" (client dials) or "reverse" (server dials)
	KMode  string `json:"kmode"`
	Sndwnd int    `json:"sndwnd"`
	Rcvwnd int    `json:"rcvwnd"`
	MTU    int    `json:"mtu"`
	Dshard int    `json:"dshard"`
	Pshard int    `json:"pshard"`
}

// kcpVariant is a KCP tuning candidate independent of tunnel mode.
type kcpVariant struct {
	label          string
	kmode          string
	sndwnd, rcvwnd int
	mtu            int
	dshard, pshard int
}

// kcpVariants is a curated, bounded set of interacting KCP profiles. The search
// is deliberately a fixed matrix rather than an exhaustive cross-product: it
// spans the delay/congestion modes, FEC on/off, a conservative and an
// aggressive MTU, and a larger window, which is enough to separate the
// meaningful regimes without ballooning the run time.
var kcpVariants = []kcpVariant{
	{"fast", "fast", 256, 1024, 1350, 0, 0},
	{"fast2", "fast2", 256, 1024, 1350, 0, 0},
	{"fast3", "fast3", 256, 1024, 1350, 0, 0},
	{"fast2+fec", "fast2", 256, 1024, 1350, 10, 3},
	{"fast2+mtu1200", "fast2", 256, 1024, 1200, 0, 0},
	{"fast2+bigwin", "fast2", 512, 2048, 1350, 0, 0},
}

// buildCombos expands the KCP variants across the requested tunnel modes.
func buildCombos(modes []Mode) []Combo {
	combos := make([]Combo, 0, len(modes)*len(kcpVariants))
	for _, m := range modes {
		for _, v := range kcpVariants {
			combos = append(combos, Combo{
				Label:  v.label,
				Mode:   string(m),
				KMode:  v.kmode,
				Sndwnd: v.sndwnd,
				Rcvwnd: v.rcvwnd,
				MTU:    v.mtu,
				Dshard: v.dshard,
				Pshard: v.pshard,
			})
		}
	}
	return combos
}

// applyKCP clones the base KCP config and overrides it with this combo's
// tuning. Encryption (Block/Key), smux buffers, and keepalive are preserved
// from the base configuration.
func (c Combo) applyKCP(base conf.KCP) conf.KCP {
	k := base
	k.Mode = c.KMode
	k.Sndwnd = c.Sndwnd
	k.Rcvwnd = c.Rcvwnd
	k.MTU = c.MTU
	k.Dshard = c.Dshard
	k.Pshard = c.Pshard
	return k
}
