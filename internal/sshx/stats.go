package sshx

import (
	"bufio"
	"math"
	"strconv"
	"strings"
	"time"
)

type cpuTimes struct{ total, idle uint64 }
type netCounters struct{ rx, tx uint64 }

type MemStat struct {
	Total     uint64 `json:"total"`
	Used      uint64 `json:"used"`
	Available uint64 `json:"available"`
	SwapTotal uint64 `json:"swapTotal"`
	SwapUsed  uint64 `json:"swapUsed"`
}

type NetStat struct {
	RxBps   float64 `json:"rxBps"`
	TxBps   float64 `json:"txBps"`
	RxTotal uint64  `json:"rxTotal"`
	TxTotal uint64  `json:"txTotal"`
}

type Disk struct {
	Mount string  `json:"mount"`
	FS    string  `json:"fs"`
	Total uint64  `json:"total"`
	Used  uint64  `json:"used"`
	Pct   float64 `json:"pct"`
}

type Sample struct {
	CPU      float64    `json:"cpu"`
	Mem      MemStat    `json:"mem"`
	Net      NetStat    `json:"net"`
	Load     [3]float64 `json:"load"`
	Uptime   float64    `json:"uptime"`
	Disks    []Disk     `json:"disks"`
	OS       string     `json:"os"`
	Kernel   string     `json:"kernel"`
	Arch     string     `json:"arch"`
	CPUs     int        `json:"cpus"`
	Procs    int        `json:"procs"`
	Hostname string     `json:"hostname"`
	TS       int64      `json:"ts"`
}

const sampleCmd = `/bin/sh -c '
echo "@@stat"; head -n1 /proc/stat 2>/dev/null
echo "@@mem"; grep -E "^(MemTotal|MemAvailable|MemFree|Buffers|Cached|SwapTotal|SwapFree):" /proc/meminfo 2>/dev/null
echo "@@net"; cat /proc/net/dev 2>/dev/null
echo "@@load"; cat /proc/loadavg 2>/dev/null
echo "@@uptime"; cat /proc/uptime 2>/dev/null
echo "@@df"; df -Pk 2>/dev/null
echo "@@os"; grep -E "^(PRETTY_NAME|VERSION_ID)=" /etc/os-release 2>/dev/null
echo "@@meta"; hostname 2>/dev/null; uname -r 2>/dev/null; uname -m 2>/dev/null; nproc 2>/dev/null || grep -c ^processor /proc/cpuinfo 2>/dev/null; ps -e 2>/dev/null | wc -l
'`

// Sample collects one metrics snapshot over the existing SSH connection.
func (s *Session) Sample() (*Sample, error) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()

	out, err := s.Exec(sampleCmd, 9*time.Second)
	if err != nil && len(out) == 0 {
		return nil, err
	}
	now := time.Now()
	smp := &Sample{TS: now.UnixMilli(), Disks: []Disk{}}
	if s.lastSample != nil {
		smp.CPU = s.lastSample.CPU
	}

	sections := map[string][]string{}
	cur := ""
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.HasPrefix(line, "@@") {
			cur = strings.TrimPrefix(line, "@@")
			continue
		}
		if cur != "" {
			sections[cur] = append(sections[cur], line)
		}
	}

	// CPU
	if lines := sections["stat"]; len(lines) > 0 {
		f := strings.Fields(lines[0])
		if len(f) >= 5 {
			var ct cpuTimes
			for i := 1; i < len(f) && i <= 8; i++ {
				v, _ := strconv.ParseUint(f[i], 10, 64)
				ct.total += v
				if i == 4 || i == 5 {
					ct.idle += v
				}
			}
			// A too-short window (two samples back to back, e.g. on attach)
			// yields a meaningless ratio such as 100%. Keep the previous value.
			if s.prevCPU.total > 0 && ct.total > s.prevCPU.total && now.Sub(s.prevSample) >= 900*time.Millisecond {
				dt := float64(ct.total - s.prevCPU.total)
				di := float64(ct.idle - s.prevCPU.idle)
				smp.CPU = math.Round((1-di/dt)*1000) / 10
				if smp.CPU < 0 {
					smp.CPU = 0
				}
			}
			s.prevCPU = ct
		}
	}

	// Memory
	mem := map[string]uint64{}
	for _, line := range sections["mem"] {
		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		v := strings.Fields(parts[1])
		if len(v) == 0 {
			continue
		}
		n, _ := strconv.ParseUint(v[0], 10, 64)
		mem[parts[0]] = n * 1024
	}
	smp.Mem.Total = mem["MemTotal"]
	smp.Mem.Available = mem["MemAvailable"]
	if smp.Mem.Available == 0 {
		smp.Mem.Available = mem["MemFree"] + mem["Buffers"] + mem["Cached"]
	}
	if smp.Mem.Total > smp.Mem.Available {
		smp.Mem.Used = smp.Mem.Total - smp.Mem.Available
	}
	smp.Mem.SwapTotal = mem["SwapTotal"]
	if mem["SwapTotal"] > mem["SwapFree"] {
		smp.Mem.SwapUsed = mem["SwapTotal"] - mem["SwapFree"]
	}

	// Network
	var nc netCounters
	for _, line := range sections["net"] {
		i := strings.Index(line, ":")
		if i < 0 {
			continue
		}
		name := strings.TrimSpace(line[:i])
		if name == "lo" || name == "Inter-|" || name == "face" {
			continue
		}
		f := strings.Fields(line[i+1:])
		if len(f) < 9 {
			continue
		}
		rx, _ := strconv.ParseUint(f[0], 10, 64)
		tx, _ := strconv.ParseUint(f[8], 10, 64)
		nc.rx += rx
		nc.tx += tx
	}
	smp.Net.RxTotal = nc.rx
	smp.Net.TxTotal = nc.tx
	if s.prevNet.rx > 0 && now.After(s.prevSample) {
		secs := now.Sub(s.prevSample).Seconds()
		if secs > 0 {
			smp.Net.RxBps = math.Max(0, float64(nc.rx-s.prevNet.rx)/secs)
			smp.Net.TxBps = math.Max(0, float64(nc.tx-s.prevNet.tx)/secs)
		}
	}
	s.prevNet = nc
	s.prevSample = now

	// Load
	if lines := sections["load"]; len(lines) > 0 {
		f := strings.Fields(lines[0])
		for i := 0; i < 3 && i < len(f); i++ {
			smp.Load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}

	// Uptime
	if lines := sections["uptime"]; len(lines) > 0 {
		f := strings.Fields(lines[0])
		if len(f) > 0 {
			smp.Uptime, _ = strconv.ParseFloat(f[0], 64)
		}
	}

	// Disks
	seen := map[string]bool{}
	if lines := sections["df"]; len(lines) > 1 {
		for _, line := range lines[1:] {
			f := strings.Fields(line)
			if len(f) < 6 {
				continue
			}
			dev := f[0]
			total, _ := strconv.ParseUint(f[1], 10, 64)
			used, _ := strconv.ParseUint(f[2], 10, 64)
			mount := strings.Join(f[5:], " ")
			if total == 0 || seen[mount] {
				continue
			}
			switch dev {
			case "tmpfs", "devtmpfs", "udev", "none", "shm", "efivarfs", "squashfs":
				continue
			}
			seen[mount] = true
			pct := 0.0
			if total > 0 {
				pct = math.Round(float64(used)/float64(total)*1000) / 10
			}
			smp.Disks = append(smp.Disks, Disk{
				Mount: mount,
				FS:    dev,
				Total: total * 1024,
				Used:  used * 1024,
				Pct:   pct,
			})
		}
	}
	if len(smp.Disks) > 8 {
		smp.Disks = smp.Disks[:8]
	}

	// OS / meta
	for _, line := range sections["os"] {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			smp.OS = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
		}
	}
	meta := sections["meta"]
	if len(meta) > 0 {
		smp.Hostname = strings.TrimSpace(meta[0])
	}
	if len(meta) > 1 {
		smp.Kernel = strings.TrimSpace(meta[1])
	}
	if len(meta) > 2 {
		smp.Arch = strings.TrimSpace(meta[2])
	}
	if len(meta) > 3 {
		smp.CPUs, _ = strconv.Atoi(strings.TrimSpace(meta[3]))
	}
	if len(meta) > 4 {
		smp.Procs, _ = strconv.Atoi(strings.TrimSpace(meta[4]))
	}
	s.lastSample = smp
	return smp, nil
}

// LastSample returns the most recent snapshot without touching the network.
func (s *Session) LastSample() *Sample {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	return s.lastSample
}
