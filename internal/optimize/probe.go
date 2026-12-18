package optimize

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"
)

const (
	chunkSize   = 32 * 1024
	rttFlushGap = 2 * time.Second
)

// --- Driver-side probes ---

// probeRTT sends `count` timestamped fixed-size probes at the given interval on
// an echo stream and summarizes the returned round-trip times. Each probe
// carries the driver's own send timestamp, so RTT is computed entirely on the
// driver's clock (no cross-host clock synchronization needed).
func probeRTT(strm net.Conn, count, intervalMs, payload int) RTTStats {
	if payload < 16 {
		payload = 16
	}

	var mu sync.Mutex
	var samples []time.Duration
	readerDone := make(chan struct{})

	go func() {
		defer close(readerDone)
		buf := make([]byte, payload)
		for {
			if _, err := io.ReadFull(strm, buf); err != nil {
				return
			}
			sendNano := int64(binary.BigEndian.Uint64(buf[8:16]))
			rtt := time.Duration(time.Now().UnixNano() - sendNano)
			mu.Lock()
			samples = append(samples, rtt)
			mu.Unlock()
		}
	}()

	wbuf := make([]byte, payload)
	interval := time.Duration(intervalMs) * time.Millisecond
	for i := 0; i < count; i++ {
		binary.BigEndian.PutUint64(wbuf[0:8], uint64(i))
		binary.BigEndian.PutUint64(wbuf[8:16], uint64(time.Now().UnixNano()))
		if _, err := strm.Write(wbuf); err != nil {
			break
		}
		time.Sleep(interval)
	}

	// Let late echoes drain, then unblock the reader.
	strm.SetReadDeadline(time.Now().Add(rttFlushGap))
	<-readerDone

	mu.Lock()
	defer mu.Unlock()
	return rttStats(samples, count)
}

// probeUpload measures sustained upload goodput by writing to the stream for
// the measurement window. smux/KCP back-pressure means the sustained write rate
// tracks delivered throughput once buffers fill.
func probeUpload(strm net.Conn, window time.Duration, maxBytes int64) float64 {
	buf := make([]byte, chunkSize)
	strm.SetWriteDeadline(time.Now().Add(window + 5*time.Second))
	start := time.Now()
	var total int64
	for time.Since(start) < window && (maxBytes <= 0 || total < maxBytes) {
		n, err := strm.Write(buf)
		total += int64(n)
		if err != nil {
			break
		}
	}
	return mbps(total, time.Since(start))
}

// probeDownload measures sustained download goodput by draining the stream the
// cooperator blasts for the measurement window.
func probeDownload(strm net.Conn, window time.Duration, maxBytes int64) float64 {
	buf := make([]byte, chunkSize)
	strm.SetReadDeadline(time.Now().Add(window + 5*time.Second))
	start := time.Now()
	var total int64
	for time.Since(start) < window && (maxBytes <= 0 || total < maxBytes) {
		n, err := strm.Read(buf)
		total += int64(n)
		if err != nil {
			break
		}
	}
	return mbps(total, time.Since(start))
}

// --- Cooperator-side stream handlers ---

// echoStream mirrors every byte back to the driver (serves probeRTT).
func echoStream(strm net.Conn) { _, _ = io.Copy(strm, strm) }

// drainStream discards everything the driver sends (serves probeUpload).
func drainStream(strm net.Conn) { _, _ = io.Copy(io.Discard, strm) }

// blastStream sends until the driver closes the stream (serves probeDownload).
func blastStream(strm net.Conn) {
	buf := make([]byte, chunkSize)
	for {
		if _, err := strm.Write(buf); err != nil {
			return
		}
	}
}
