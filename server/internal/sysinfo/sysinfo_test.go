package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadFakeSysfs(t *testing.T) {
	root := t.TempDir()
	w := func(p, v string) { _ = os.MkdirAll(filepath.Dir(p), 0o755); _ = os.WriteFile(p, []byte(v), 0o644) }
	w(filepath.Join(root, "proc", "meminfo"), "MemTotal:  5874380 kB\nMemFree: 1 kB\nMemAvailable:  2969108 kB\n")
	w(filepath.Join(root, "proc", "loadavg"), "0.50 0.40 0.30 1/200 123")
	w(filepath.Join(root, "sys", "class", "power_supply", "battery", "capacity"), "53\n")
	w(filepath.Join(root, "sys", "class", "power_supply", "battery", "temp"), "346\n")
	w(filepath.Join(root, "sys", "class", "power_supply", "battery", "status"), "Charging\n")
	w(filepath.Join(root, "sys", "class", "thermal", "thermal_zone0", "temp"), "41000\n")
	in := (&Service{Sysfs: filepath.Join(root, "sys"), Proc: filepath.Join(root, "proc")}).Read()
	if in.MemTotal != 5874380*1024 || in.Load[0] != 0.5 || in.Battery.Capacity != 53 || in.Battery.TempC != 34.6 ||
		in.Battery.Status != "Charging" || in.CPUTempC != 41 {
		t.Fatalf("%+v", in)
	}
}
