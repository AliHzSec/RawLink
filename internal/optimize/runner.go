package optimize

import (
	"context"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/AliHzSec/rawlink/internal/conf"
	"github.com/AliHzSec/rawlink/internal/flog"
	"github.com/AliHzSec/rawlink/internal/tnet"
)

const rttPayload = 64

// Each combo tears down its session and the next one re-establishes on the same
// diag port. comboSettle lets the previous session's packets drain before the
// next listener's pcap starts capturing, so the listener never latches onto the
// dying combo's KCP conversation id (which would desync both ends). dialLead is
// the extra wait the dialing side takes so the listening side is always up first.
const (
	comboSettle = 1 * time.Second
	dialLead    = 1 * time.Second
)

// comboDelay is how long a side waits before establishing a combo. The dialer
// waits longer so the listener is ready before the first handshake packet.
func comboDelay(isDialer bool) time.Duration {
	if isDialer {
		return comboSettle + dialLead
	}
	return comboSettle
}

// runDriver is the client side: send the plan, benchmark each combo, fetch the
// peer's system info, and produce the report.
func runDriver(ctx context.Context, o *Options) error {
	cfg := o.Config
	baseKCP := cfg.Transport.KCP
	netCfg := diagNetwork(cfg.Network, o.DiagPort)

	peer, err := o.peerAddr()
	if err != nil {
		return err
	}

	combos := buildCombos(o.Modes)
	plan := Plan{
		Version:         protoVersion,
		RTTCount:        o.RTTCount,
		RTTIntervalMs:   o.RTTIntervalMs,
		RTTPayload:      rttPayload,
		ThroughputBytes: o.MaxBytes,
		Combos:          combos,
	}

	flog.Infof("optimize: sending test plan (%d combos) to %s", len(combos), peer.IP)
	if err := sendPlan(peer, baseKCP, netCfg, plan); err != nil {
		return fmt.Errorf("plan exchange failed: %w", err)
	}

	localSI := collectSysInfo(cfg.Network.Interface_)

	results := make([]ComboResult, 0, len(combos))
	for i, combo := range combos {
		if ctx.Err() != nil {
			break
		}
		// Each combo gets its own port so sessions never cross-contaminate.
		comboPort := o.DiagPort + 1 + i
		comboNet := diagNetwork(cfg.Network, comboPort)
		comboPeer := withPort(peer, comboPort)
		// Driver dials in normal mode, listens in reverse mode.
		sleepCtx(ctx, comboDelay(combo.Mode == string(ModeNormal)))
		flog.Infof("optimize: [%d/%d] measuring %s/%s", i+1, len(combos), combo.Mode, combo.Label)
		results = append(results, measureCombo(ctx, o, combo, comboPeer, baseKCP, comboNet))
	}

	// The final sysinfo exchange is another dial into the cooperator's listener.
	sleepCtx(ctx, comboDelay(true))
	remoteSI, err := fetchRemoteSysInfo(peer, baseKCP, netCfg)
	if err != nil {
		flog.Warnf("optimize: could not fetch peer system info: %v", err)
	}

	rep := buildReport(cfg, o, localSI, remoteSI, results)
	return emitReport(o, rep)
}

// measureCombo establishes one session with the combo's KCP parameters and runs
// the RTT, upload, and download probes over it.
func measureCombo(ctx context.Context, o *Options, combo Combo, peer *net.UDPAddr, baseKCP *conf.KCP, netCfg conf.Network) ComboResult {
	res := ComboResult{Combo: combo}
	kcpCfg := combo.applyKCP(*baseKCP)

	var sess *diagSession
	var err error
	if combo.Mode == string(ModeNormal) {
		// Driver dials; the hello handshake confirms the dial reached a live
		// cooperator before we spend the measurement window on it.
		sess, err = dialSession(peer, &kcpCfg, netCfg)
		if err == nil {
			if herr := helloClient(sess.conn); herr != nil {
				sess.Close()
				sess, err = nil, herr
			}
		}
	} else {
		// Driver listens; skip any stale-conversation session the listener
		// latches onto from the previous combo's teardown.
		sess, err = acceptLiveSession(ctx, &kcpCfg, netCfg)
	}
	if err != nil {
		res.Err = err.Error()
		return res
	}
	defer sess.Close()

	before := snmpSnapshot()

	if s, err := openKind(sess.conn, kindEcho); err != nil {
		res.Err = fmt.Sprintf("rtt: %v", err)
		return res
	} else {
		res.RTT = probeRTT(s, o.RTTCount, o.RTTIntervalMs, rttPayload)
		s.Close()
	}

	if s, err := openKind(sess.conn, kindUpload); err == nil {
		res.UploadMbps = probeUpload(s, o.Window, o.MaxBytes)
		s.Close()
	}

	if s, err := openKind(sess.conn, kindDownload); err == nil {
		res.DownloadMbps = probeDownload(s, o.Window, o.MaxBytes)
		s.Close()
	}

	res.RetransPct = snmpSnapshot().retransPctSince(before)

	// Signal end of combo and wait for the ack so the cooperator stops serving
	// now instead of ~15s later on a smux keepalive timeout. Without this the
	// two sides drift apart and later combos miss each other.
	sendBye(sess.conn)
	return res
}

// sendBye tells the cooperator the combo is over and waits for its ack, which
// confirms the message was delivered before the session is torn down.
func sendBye(conn tnet.Conn) {
	s, err := conn.OpenStrm()
	if err != nil {
		return
	}
	defer s.Close()
	s.SetWriteDeadline(time.Now().Add(comboProbeTimeout))
	if _, err := s.Write([]byte{kindBye}); err != nil {
		return
	}
	s.SetReadDeadline(time.Now().Add(comboProbeTimeout))
	var b [1]byte
	_, _ = io.ReadFull(s, b[:])
}

// openKind opens a stream and writes its one-byte kind header.
func openKind(conn tnet.Conn, kind byte) (tnet.Strm, error) {
	s, err := conn.OpenStrm()
	if err != nil {
		return nil, err
	}
	s.SetWriteDeadline(time.Now().Add(establishTimeout))
	if _, err := s.Write([]byte{kind}); err != nil {
		s.Close()
		return nil, err
	}
	s.SetWriteDeadline(time.Time{})
	return s, nil
}

// comboProbeTimeout bounds how long a listener waits for proof that an accepted
// session is the live peer (a stream arriving, or a hello echo) before treating
// it as a stale conversation left over from the previous combo.
const comboProbeTimeout = 3 * time.Second

// helloClient runs the driver's liveness handshake over a fresh stream: send one
// byte, read one back. A stale or dead session fails fast here instead of
// silently reporting 100% loss across the whole combo.
func helloClient(conn tnet.Conn) error {
	s, err := conn.OpenStrm()
	if err != nil {
		return err
	}
	defer s.Close()
	s.SetWriteDeadline(time.Now().Add(comboProbeTimeout))
	if _, err := s.Write([]byte{kindHello}); err != nil {
		return err
	}
	s.SetReadDeadline(time.Now().Add(comboProbeTimeout))
	var b [1]byte
	_, err = io.ReadFull(s, b[:])
	return err
}

// acceptStrmTimeout accepts the next stream but gives up after d, closing the
// session to unblock the pending accept. smux AcceptStream has no deadline of
// its own, so the timeout is enforced by closing the connection.
func acceptStrmTimeout(conn tnet.Conn, d time.Duration) (tnet.Strm, error) {
	type result struct {
		s   tnet.Strm
		err error
	}
	ch := make(chan result, 1)
	go func() {
		s, err := conn.AcceptStrm()
		ch <- result{s, err}
	}()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case r := <-ch:
		return r.s, r.err
	case <-timer.C:
		conn.Close()
		return nil, fmt.Errorf("no stream within %s", d)
	}
}

// acceptLiveSession is the driver's listen path (reverse combos). It accepts
// sessions until the hello handshake confirms a live cooperator, discarding
// stale conversations the listener captured from the previous combo.
func acceptLiveSession(ctx context.Context, kcpCfg *conf.KCP, netCfg conf.Network) (*diagSession, error) {
	l, err := diagListener(kcpCfg, netCfg)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()

	deadline := time.Now().Add(establishTimeout)
	for time.Now().Before(deadline) {
		timer := time.AfterFunc(time.Until(deadline), func() { l.Close() })
		conn, err := l.Accept()
		timer.Stop()
		if err != nil {
			l.Close()
			return nil, err
		}
		if herr := helloClient(conn); herr != nil {
			conn.Close()
			continue
		}
		return &diagSession{conn: conn, lis: l}, nil
	}
	l.Close()
	return nil, fmt.Errorf("no live reverse session within %s", establishTimeout)
}

// serveLiveCombo is the cooperator's listen path (normal combos). It accepts
// sessions until one produces a live stream, then serves it. Stale
// conversations from the previous combo yield no stream and are dropped.
func serveLiveCombo(ctx context.Context, l tnet.Listener, si SysInfo) {
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()

	deadline := time.Now().Add(establishTimeout)
	for time.Now().Before(deadline) {
		timer := time.AfterFunc(time.Until(deadline), func() { l.Close() })
		conn, err := l.Accept()
		timer.Stop()
		if err != nil {
			return
		}
		first, err := acceptStrmTimeout(conn, comboProbeTimeout)
		if err != nil {
			conn.Close()
			continue
		}
		if !handleStream(first, si) {
			serveSession(conn, si)
		}
		conn.Close()
		return
	}
}

// runCooperator is the server side: receive the plan, then serve each combo
// session and the final system-info session.
func runCooperator(ctx context.Context, o *Options) error {
	cfg := o.Config
	baseKCP := cfg.Transport.KCP
	netCfg := diagNetwork(cfg.Network, o.DiagPort)
	si := collectSysInfo(cfg.Network.Interface_)

	var clientPeer *net.UDPAddr
	if cfg.Client.Addr != nil {
		clientPeer = &net.UDPAddr{IP: cfg.Client.Addr.IP, Port: o.DiagPort}
	}

	flog.Infof("optimize: waiting for the test plan on port %d", o.DiagPort)
	plan, err := receivePlan(ctx, baseKCP, netCfg)
	if err != nil {
		return fmt.Errorf("plan receive failed: %w", err)
	}
	flog.Infof("optimize: received plan with %d combos", len(plan.Combos))

	for i, combo := range plan.Combos {
		if ctx.Err() != nil {
			break
		}
		// Cooperator dials in reverse mode, listens in normal mode. Mirror the
		// driver's settle so the listening side is up before the dialer connects.
		sleepCtx(ctx, comboDelay(combo.Mode == string(ModeReverse)))
		flog.Infof("optimize: [%d/%d] serving %s/%s", i+1, len(plan.Combos), combo.Mode, combo.Label)
		kcpCfg := combo.applyKCP(*baseKCP)
		// Must match the driver's per-combo port (same combo index, same order).
		comboPort := o.DiagPort + 1 + i
		comboNet := diagNetwork(cfg.Network, comboPort)

		if combo.Mode == string(ModeReverse) {
			if clientPeer == nil {
				flog.Warnf("optimize: cannot test reverse combo %s: client.addr not set; skipping", combo.Label)
				sleepCtx(ctx, establishTimeout) // stay in lockstep with the driver
				continue
			}
			// Cooperator dials; the driver listens and serves.
			sess, e := dialSession(withPort(clientPeer, comboPort), &kcpCfg, comboNet)
			if e != nil {
				flog.Warnf("optimize: combo %s establish failed: %v", combo.Label, e)
				continue
			}
			serveSession(sess.conn, si)
			sess.Close()
			continue
		}
		// Normal combo: cooperator listens and must skip stale conversations
		// from the previous combo before serving the live driver session.
		l, e := diagListener(&kcpCfg, comboNet)
		if e != nil {
			flog.Warnf("optimize: combo %s listen failed: %v", combo.Label, e)
			continue
		}
		serveLiveCombo(ctx, l, si)
		l.Close()
	}

	// Final sysinfo session: cooperator listens, so settle like any listener.
	sleepCtx(ctx, comboDelay(false))
	final, err := listenSession(ctx, baseKCP, netCfg, establishTimeout)
	if err != nil {
		return nil // the driver may already have finished
	}
	serveSession(final.conn, si)
	final.Close()
	return nil
}

// serveSession serves measurement streams until the driver sends a bye (end of
// combo) or the session dies. The driver uses one stream at a time, so streams
// are handled synchronously; bye then returns promptly to keep both sides in
// lockstep instead of waiting for a smux keepalive timeout.
func serveSession(conn tnet.Conn, si SysInfo) {
	for {
		s, err := conn.AcceptStrm()
		if err != nil {
			return
		}
		if handleStream(s, si) {
			return
		}
	}
}

// handleStream processes one stream and reports whether the driver signalled bye.
func handleStream(s tnet.Strm, si SysInfo) bool {
	defer s.Close()
	var k [1]byte
	if _, err := io.ReadFull(s, k[:]); err != nil {
		return false
	}
	switch k[0] {
	case kindEcho:
		echoStream(s)
	case kindUpload:
		drainStream(s)
	case kindDownload:
		blastStream(s)
	case kindSysinfo:
		_ = writeJSON(s, si)
	case kindHello:
		_, _ = s.Write([]byte{1})
	case kindBye:
		_, _ = s.Write([]byte{1})
		return true
	}
	return false
}

// Plan handshake tuning. Re-establishing a raw KCP session on the diag port at
// startup is racy: the dialer can beat the listener's pcap coming up, which
// aborts a single-shot exchange. So the driver retries and the cooperator keeps
// accepting until one attempt delivers a valid plan.
const (
	planAttempts       = 6
	planRetryDelay     = 2 * time.Second
	planAckTimeout     = 8 * time.Second
	planReceiveTimeout = 90 * time.Second
)

// sendPlan dials the peer and delivers the test plan, waiting for an ack so both
// ends are synchronized before the benchmark loop starts. It retries because the
// cooperator's listener may not be capturing yet on the first attempt.
func sendPlan(peer *net.UDPAddr, baseKCP *conf.KCP, netCfg conf.Network, plan Plan) error {
	var lastErr error
	for attempt := 1; attempt <= planAttempts; attempt++ {
		if attempt > 1 {
			time.Sleep(planRetryDelay)
		}
		if err := trySendPlan(peer, baseKCP, netCfg, plan); err != nil {
			lastErr = err
			flog.Warnf("optimize: plan exchange attempt %d/%d failed: %v", attempt, planAttempts, err)
			continue
		}
		return nil
	}
	return lastErr
}

func trySendPlan(peer *net.UDPAddr, baseKCP *conf.KCP, netCfg conf.Network, plan Plan) error {
	sess, err := dialSession(peer, baseKCP, netCfg)
	if err != nil {
		return err
	}
	defer sess.Close()

	s, err := sess.conn.OpenStrm()
	if err != nil {
		return err
	}
	defer s.Close()

	s.SetWriteDeadline(time.Now().Add(planAckTimeout))
	if _, err := s.Write([]byte{kindPlan}); err != nil {
		return err
	}
	if err := writeJSON(s, plan); err != nil {
		return err
	}
	s.SetReadDeadline(time.Now().Add(planAckTimeout))
	var ack [1]byte
	_, err = io.ReadFull(s, ack[:])
	return err
}

// receivePlan keeps a listener open and accepts sessions until one delivers a
// valid plan, acking receipt. This absorbs failed driver attempts (each a
// separate session) without aborting the whole run.
func receivePlan(ctx context.Context, baseKCP *conf.KCP, netCfg conf.Network) (Plan, error) {
	l, err := diagListener(baseKCP, netCfg)
	if err != nil {
		return Plan{}, err
	}
	defer l.Close()

	timer := time.AfterFunc(planReceiveTimeout, func() { l.Close() })
	defer timer.Stop()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()

	deadline := time.Now().Add(planReceiveTimeout)
	for time.Now().Before(deadline) {
		conn, err := l.Accept()
		if err != nil {
			return Plan{}, err
		}
		if plan, ok := tryReadPlan(conn); ok {
			return plan, nil
		}
		conn.Close()
	}
	return Plan{}, fmt.Errorf("timed out waiting for a valid plan")
}

// tryReadPlan reads and acks a plan over one accepted session. On success it
// holds the session open until the driver closes it, so KCP actually delivers
// the ack before teardown.
func tryReadPlan(conn tnet.Conn) (Plan, bool) {
	s, err := conn.AcceptStrm()
	if err != nil {
		return Plan{}, false
	}
	defer s.Close()

	s.SetReadDeadline(time.Now().Add(planAckTimeout))
	var k [1]byte
	if _, err := io.ReadFull(s, k[:]); err != nil {
		return Plan{}, false
	}
	if k[0] != kindPlan {
		return Plan{}, false
	}
	var plan Plan
	if err := readJSON(s, &plan); err != nil {
		return Plan{}, false
	}
	if _, err := s.Write([]byte{1}); err != nil { // ack
		return Plan{}, false
	}
	s.SetReadDeadline(time.Now().Add(establishTimeout))
	_, _ = io.Copy(io.Discard, s)
	return plan, true
}

// fetchRemoteSysInfo dials the peer and retrieves its system info.
func fetchRemoteSysInfo(peer *net.UDPAddr, baseKCP *conf.KCP, netCfg conf.Network) (SysInfo, error) {
	sess, err := dialSession(peer, baseKCP, netCfg)
	if err != nil {
		return SysInfo{}, err
	}
	defer sess.Close()

	s, err := sess.conn.OpenStrm()
	if err != nil {
		return SysInfo{}, err
	}
	defer s.Close()

	s.SetWriteDeadline(time.Now().Add(establishTimeout))
	if _, err := s.Write([]byte{kindSysinfo}); err != nil {
		return SysInfo{}, err
	}
	s.SetReadDeadline(time.Now().Add(establishTimeout))
	var si SysInfo
	if err := readJSON(s, &si); err != nil {
		return SysInfo{}, err
	}
	sendBye(sess.conn) // let the cooperator's final serve return promptly
	return si, nil
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
