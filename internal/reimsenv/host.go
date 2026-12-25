package reimsenv

import (
	"context"
	"runtime"
)

type GPU struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Compat string `json:"compat"`
}

type Host struct {
	OS             string  `json:"os"`
	Arch           string  `json:"arch"`
	LogicalCPUs    int     `json:"logicalCPUs"`
	TotalRAMGB     float64 `json:"totalRAMGB"`
	AvailableRAMGB float64 `json:"availableRAMGB"`
	GPUs           []GPU   `json:"gpus"`
}

func InspectHost(ctx context.Context) Host {
	host := Host{
		OS: runtime.GOOS, Arch: runtime.GOARCH, LogicalCPUs: runtime.NumCPU(), GPUs: []GPU{},
	}
	inspectHost(ctx, &host)
	return host
}

type PickRequest struct {
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Filter      string `json:"filter"`
	InitialPath string `json:"initialPath"`
	ImportDisk  bool   `json:"importDisk,omitempty"`
}

type PickResult struct {
	Path     string       `json:"path,omitempty"`
	Name     string       `json:"name,omitempty"`
	Canceled bool         `json:"canceled"`
	Import   *ImportFiles `json:"import,omitempty"`
}
