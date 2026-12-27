package model

import (
	"errors"
	"net"
	"strconv"
)

// Numbers says how hard a server works. Nil means "not known".
type Numbers struct {
	CPU       *float64 `json:"cpu"`
	Memory    *float64 `json:"memory"`
	Disk      *float64 `json:"disk"`
	Heat      *float64 `json:"heat"`
	MemUsed   int64    `json:"memUsed,omitempty"` // bytes
	MemTotal  int64    `json:"memTotal,omitempty"`
	DiskUsed  int64    `json:"diskUsed,omitempty"`
	DiskTotal int64    `json:"diskTotal,omitempty"`
	Uptime    int64    `json:"uptime,omitempty"` // seconds
	Drives    []Drive  `json:"drives,omitempty"`
}

func SplitPort(address string) (string, int, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || host == "" {
		return "", 0, errors.New("bad port")
	}
	return host, n, nil
}

func Share(used, total int64) *float64 {
	if used <= 0 || total <= 0 {
		return nil
	}
	v := float64(used) / float64(total) * 100
	return &v
}
