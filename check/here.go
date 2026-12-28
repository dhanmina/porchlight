package check

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/dhanmina/porchlight/model"
)

// Here reads the numbers of the server that Porchlight runs on. Linux shows them to every
// container, so this needs no rights and no other program.
type Here struct {
	Dir       string // of our data, its disk is the one that counts
	all, idle uint64 // of the CPU, the last time
}

const systemFiles = "/proc"

func (h *Here) Read() Result {
	out := Result{OK: true}
	if h.all == 0 {
		// How busy the CPU is shows only between two looks.
		h.all, h.idle, _ = cpuTimes()
		time.Sleep(300 * time.Millisecond)
	}
	if all, idle, ok := cpuTimes(); ok {
		if h.all != 0 && all > h.all {
			busy := 100 * (1 - float64(idle-h.idle)/float64(all-h.all))
			busy = min(max(busy, 0), 100)
			out.CPU = &busy
		}
		h.all, h.idle = all, idle
	}
	total, free := memory()
	out.MemTotal, out.MemUsed = total, total-free
	out.Memory = model.Share(out.MemUsed, out.MemTotal)
	var disk syscall.Statfs_t
	if syscall.Statfs(h.Dir, &disk) == nil {
		size := int64(disk.Bsize)
		out.DiskUsed = (int64(disk.Blocks) - int64(disk.Bfree)) * size
		out.DiskTotal = out.DiskUsed + int64(disk.Bavail)*size
		out.Disk = model.Share(out.DiskUsed, out.DiskTotal)
	}
	out.Heat = cpuHeat()
	out.Uptime = int64(Uptime().Seconds())
	return out
}

// Uptime is how long this server runs, or 0 when nobody knows.
func Uptime() time.Duration {
	data, err := os.ReadFile(systemFiles + "/uptime")
	if err != nil {
		return 0
	}
	seconds, _ := strconv.ParseFloat(strings.Fields(string(data) + " 0")[0], 64)
	return time.Duration(seconds * float64(time.Second))
}

// Fits tells if our numbers are the ones of Docker's server. Inside a Proxmox container Linux
// shows us the whole computer, and then they would be wrong.
func Fits(news model.DockerNews) bool {
	total, _ := memory()
	return total > 0 && total == news.Memory && news.CPUs == cpus()
}

func cpus() int {
	data, _ := os.ReadFile(systemFiles + "/stat")
	n := 0
	for line := range strings.Lines(string(data)) {
		if len(line) > 3 && line[:3] == "cpu" && line[3] != ' ' {
			n++
		}
	}
	return n
}

func cpuTimes() (all, idle uint64, ok bool) {
	data, err := os.ReadFile(systemFiles + "/stat")
	if err != nil {
		return 0, 0, false
	}
	line, _, _ := strings.Cut(string(data), "\n")
	for i, text := range strings.Fields(line) {
		if i == 0 || i > 8 { // guests are part of the others already
			continue
		}
		n, err := strconv.ParseUint(text, 10, 64)
		if err != nil {
			return 0, 0, false
		}
		all += n
		if i == 4 || i == 5 { // idle, and waiting for a disk
			idle += n
		}
	}
	return all, idle, all > 0
}

func memory() (total, free int64) {
	data, err := os.ReadFile(systemFiles + "/meminfo")
	if err != nil {
		return 0, 0
	}
	for line := range strings.Lines(string(data)) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.ParseInt(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			total = n * 1024
		case "MemAvailable:":
			free = n * 1024
		}
	}
	return total, free
}

// cpuHeat finds the hottest part of the CPU, the same way as the script for other servers.
func cpuHeat() *float64 {
	hottest := func(files []string) *float64 {
		var most float64
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				continue
			}
			if v, err := strconv.ParseFloat(strings.TrimSpace(string(data)), 64); err == nil {
				if v > 1000 {
					v /= 1000
				}
				most = max(most, v)
			}
		}
		if most <= 0 || most > 150 {
			return nil
		}
		return &most
	}
	chips, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, chip := range chips {
		name, _ := os.ReadFile(chip + "/name")
		switch strings.TrimSpace(string(name)) {
		case "coretemp", "k10temp", "zenpower", "cpu_thermal":
			files, _ := filepath.Glob(chip + "/temp*_input")
			return hottest(files)
		}
	}
	zones, _ := filepath.Glob("/sys/class/thermal/thermal_zone*/temp")
	return hottest(zones)
}
