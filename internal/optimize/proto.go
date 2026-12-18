package optimize

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
)

// Diagnostic wire protocol.
//
// The two optimize instances coordinate over smux streams with a tiny,
// self-contained framing that is independent of the production tunnel protocol
// (internal/protocol is untouched). Every measurement stream begins with a
// single kind byte written by the driver (the client); the cooperator (the
// server) dispatches on it. Structured messages are length-prefixed JSON.
const (
	kindPlan     byte = 1 // driver sends the agreed test Plan
	kindEcho     byte = 2 // cooperator echoes every byte back (RTT probe)
	kindUpload   byte = 3 // driver -> cooperator bulk transfer (upload throughput)
	kindDownload byte = 4 // cooperator -> driver bulk transfer (download throughput)
	kindSysinfo  byte = 5 // cooperator returns its SysInfo and SNMP snapshot
	kindHello    byte = 6 // driver liveness probe; cooperator echoes one byte
	kindBye      byte = 7 // driver signals end of combo; cooperator stops serving
)

const (
	protoVersion = 1
	maxFrame     = 1 << 20 // 1 MiB cap on a single JSON frame
)

// writeFrame writes a length-prefixed byte slice.
func writeFrame(w io.Writer, b []byte) error {
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(b)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}

// readFrame reads a length-prefixed byte slice, rejecting oversized frames.
func readFrame(r io.Reader) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > maxFrame {
		return nil, fmt.Errorf("frame too large: %d bytes", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

func writeJSON(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFrame(w, b)
}

func readJSON(r io.Reader, v any) error {
	b, err := readFrame(r)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Plan is the test program, agreed once at the start of a run so both ends
// establish each measurement session with matching KCP parameters.
type Plan struct {
	Version         int     `json:"version"`
	RTTCount        int     `json:"rtt_count"`
	RTTIntervalMs   int     `json:"rtt_interval_ms"`
	RTTPayload      int     `json:"rtt_payload"`
	ThroughputBytes int64   `json:"throughput_bytes"`
	Combos          []Combo `json:"combos"`
}
