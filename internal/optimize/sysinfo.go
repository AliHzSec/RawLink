package optimize

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// SysInfo captures the host characteristics that bound achievable tunnel
// performance. Values that cannot be read (e.g. a missing /proc or /sys entry)
// are left zero and reported as "unknown" rather than guessed.
type SysInfo struct {
	Hostname   string `json:"hostname"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	NumCPU     int    `json:"num_cpu"`
	MemTotalMB uint64 `json:"mem_total_mb"`
	MemAvailMB uint64 `json:"mem_avail_mb"`
	FDLimit    uint64 `json:"fd_limit"`
	RmemMaxMB  uint64 `json:"rmem_max_mb"`
	WmemMaxMB  uint64 `json:"wmem_max_mb"`
	Iface      string `json:"iface"`
	IfaceMTU   int    `json:"iface_mtu"`
	TxQueueLen int    `json:"tx_queue_len"`
}

// collectSysInfo gathers local system facts. iface is the configured network
// interface name; it may be empty.
func collectSysInfo(iface string) SysInfo {
	si := SysInfo{
		OS:     runtime.GOOS,
		Arch:   runtime.GOARCH,
		NumCPU: runtime.NumCPU(),
		Iface:  iface,
	}
	if h, err := os.Hostname(); err == nil {
		si.Hostname = h
	}

	if total, avail, ok := readMemInfo(); ok {
		si.MemTotalMB = total / 1024
		si.MemAvailMB = avail / 1024
	}
	if lim, ok := readFDLimit(); ok {
		si.FDLimit = lim
	}
	if v, ok := readUintFile("/proc/sys/net/core/rmem_max"); ok {
		si.RmemMaxMB = v / (1024 * 1024)
	}
	if v, ok := readUintFile("/proc/sys/net/core/wmem_max"); ok {
		si.WmemMaxMB = v / (1024 * 1024)
	}
	if iface != "" {
		if v, ok := readIntFile("/sys/class/net/" + iface + "/mtu"); ok {
			si.IfaceMTU = v
		}
		if v, ok := readIntFile("/sys/class/net/" + iface + "/tx_queue_len"); ok {
			si.TxQueueLen = v
		}
	}
	return si
}

// readMemInfo returns MemTotal and MemAvailable from /proc/meminfo, in kB.
func readMemInfo() (total, avail uint64, ok bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	var haveTotal, haveAvail bool
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			total, haveTotal = v, true
		case "MemAvailable:":
			avail, haveAvail = v, true
		}
	}
	return total, avail, haveTotal && haveAvail
}

func readFDLimit() (uint64, bool) {
	var rl syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rl); err != nil {
		return 0, false
	}
	return rl.Cur, true
}

func readUintFile(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func readIntFile(path string) (int, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0, false
	}
	return v, true
}
