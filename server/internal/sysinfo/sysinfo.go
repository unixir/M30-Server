// Package sysinfo reports the phone's health for the dashboard: load, memory, disk, battery, temperature.
package sysinfo

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"m30cloud/internal/httpx"
)

type Service struct {
	Data  string // path whose filesystem is reported
	Sysfs string // usually /sys; the container mounts the host's at /host/sys
	Proc  string // usually /proc
	Free  func(string) (total, free uint64, err error)
}

type Battery struct {
	Present  bool    `json:"present"`
	Capacity int     `json:"capacity"`
	Status   string  `json:"status"`
	TempC    float64 `json:"tempC"`
}

type Info struct {
	Hostname  string     `json:"hostname"`
	Uptime    int64      `json:"uptime"`
	Load      [3]float64 `json:"load"`
	CPUs      int        `json:"cpus"`
	MemTotal  int64      `json:"memTotal"`
	MemAvail  int64      `json:"memAvail"`
	DiskTotal uint64     `json:"diskTotal"`
	DiskFree  uint64     `json:"diskFree"`
	CPUTempC  float64    `json:"cpuTempC"`
	Battery   Battery    `json:"battery"`
	Time      int64      `json:"time"`
}

func (s *Service) Routes(mux *http.ServeMux, req func(http.Handler) http.Handler) {
	mux.Handle("GET /api/system", req(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, s.Read())
	})))
}

func (s *Service) Read() Info {
	var in Info
	in.Hostname, _ = os.Hostname()
	in.Time = time.Now().Unix()
	if f := fields(s.readFile(filepath.Join(s.Proc, "uptime"))); len(f) > 0 {
		v, _ := strconv.ParseFloat(f[0], 64)
		in.Uptime = int64(v)
	}
	if f := fields(s.readFile(filepath.Join(s.Proc, "loadavg"))); len(f) >= 3 {
		for i := range 3 {
			in.Load[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}
	for _, line := range strings.Split(s.readFile(filepath.Join(s.Proc, "cpuinfo")), "\n") {
		if strings.HasPrefix(line, "processor") {
			in.CPUs++
		}
	}
	in.MemTotal, in.MemAvail = ParseMeminfo(s.readFile(filepath.Join(s.Proc, "meminfo")))
	if s.Free != nil {
		in.DiskTotal, in.DiskFree, _ = s.Free(s.Data)
	}
	in.Battery = s.battery()
	in.CPUTempC = s.cpuTemp()
	return in
}

func (s *Service) readFile(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func fields(s string) []string { return strings.Fields(s) }

// ParseMeminfo returns MemTotal and MemAvailable in bytes.
func ParseMeminfo(s string) (total, avail int64) {
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		v, _ := strconv.ParseInt(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			total = v * 1024
		case "MemAvailable:":
			avail = v * 1024
		}
	}
	return
}

func (s *Service) battery() Battery {
	dir := filepath.Join(s.Sysfs, "class", "power_supply", "battery")
	capStr := s.readFile(filepath.Join(dir, "capacity"))
	if capStr == "" {
		return Battery{}
	}
	b := Battery{Present: true, Status: s.readFile(filepath.Join(dir, "status"))}
	b.Capacity, _ = strconv.Atoi(capStr)
	if t, err := strconv.ParseFloat(s.readFile(filepath.Join(dir, "temp")), 64); err == nil {
		b.TempC = t / 10 // Android reports tenths of a degree
	}
	return b
}

// cpuTemp returns the hottest thermal zone, in °C.
func (s *Service) cpuTemp() float64 {
	zones, _ := filepath.Glob(filepath.Join(s.Sysfs, "class", "thermal", "thermal_zone*", "temp"))
	best := 0.0
	for _, z := range zones {
		v, err := strconv.ParseFloat(s.readFile(z), 64)
		if err != nil {
			continue
		}
		if v > 1000 {
			v /= 1000 // millidegrees
		}
		if v > best && v < 150 {
			best = v
		}
	}
	return best
}
