// Package sys samples host metrics for the overview page.
package sys

import (
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"github.com/shirou/gopsutil/v4/process"
)

type Stats struct {
	Hostname  string  `json:"hostname"`
	OS        string  `json:"os"`
	Kernel    string  `json:"kernel"`
	Arch      string  `json:"arch"`
	Uptime    uint64  `json:"uptime"`
	CPUs      int     `json:"cpus"`
	CPU       float64 `json:"cpu"` // percent
	Load1     float64 `json:"load1"`
	MemUsed   uint64  `json:"mem_used"`
	MemTotal  uint64  `json:"mem_total"`
	SwapUsed  uint64  `json:"swap_used"`
	SwapTotal uint64  `json:"swap_total"`
	DiskUsed  uint64  `json:"disk_used"`
	DiskTotal uint64  `json:"disk_total"`
	RxRate    float64 `json:"rx_rate"` // bytes/s
	TxRate    float64 `json:"tx_rate"`
	ProcRSS   uint64  `json:"proc_rss"` // this process
}

// Sampler keeps the previous network counters to compute rates and samples
// CPU in the background so requests never block.
type Sampler struct {
	mu       sync.Mutex
	cpu      float64
	rx, tx   float64
	lastRx   uint64
	lastTx   uint64
	lastTime time.Time
}

func NewSampler() *Sampler {
	s := &Sampler{}
	go s.loop()
	return s
}

func (s *Sampler) loop() {
	for {
		pct, err := cpu.Percent(2*time.Second, false)
		var rx, tx uint64
		if io, err := net.IOCounters(false); err == nil && len(io) > 0 {
			rx, tx = io[0].BytesRecv, io[0].BytesSent
		}
		now := time.Now()
		s.mu.Lock()
		if err == nil && len(pct) > 0 {
			s.cpu = pct[0]
		}
		if !s.lastTime.IsZero() {
			dt := now.Sub(s.lastTime).Seconds()
			if dt > 0 && rx >= s.lastRx && tx >= s.lastTx {
				s.rx = float64(rx-s.lastRx) / dt
				s.tx = float64(tx-s.lastTx) / dt
			}
		}
		s.lastRx, s.lastTx, s.lastTime = rx, tx, now
		s.mu.Unlock()
	}
}

func (s *Sampler) Stats() Stats {
	st := Stats{Arch: runtime.GOARCH, CPUs: runtime.NumCPU()}
	if h, err := host.Info(); err == nil {
		st.Hostname, st.OS, st.Kernel, st.Uptime = h.Hostname, h.Platform+" "+h.PlatformVersion, h.KernelVersion, h.Uptime
	}
	if l, err := load.Avg(); err == nil {
		st.Load1 = l.Load1
	}
	if m, err := mem.VirtualMemory(); err == nil {
		st.MemUsed, st.MemTotal = m.Total-m.Available, m.Total
	}
	if sw, err := mem.SwapMemory(); err == nil {
		st.SwapUsed, st.SwapTotal = sw.Used, sw.Total
	}
	if d, err := disk.Usage("/"); err == nil {
		st.DiskUsed, st.DiskTotal = d.Used, d.Total
	}
	if p, err := process.NewProcess(int32(os.Getpid())); err == nil {
		if mi, err := p.MemoryInfo(); err == nil {
			st.ProcRSS = mi.RSS
		}
	}
	s.mu.Lock()
	st.CPU, st.RxRate, st.TxRate = s.cpu, s.rx, s.tx
	s.mu.Unlock()
	return st
}
