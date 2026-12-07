package reimsenv

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

func inspectHost(ctx context.Context, host *Host) {
	var memory struct {
		Length, Load                 uint32
		TotalPhys, AvailPhys         uint64
		TotalPageFile, AvailPageFile uint64
		TotalVirtual, AvailVirtual   uint64
		AvailExtendedVirtual         uint64
	}
	memory.Length = uint32(unsafe.Sizeof(memory))
	if ok, _, _ := kernel32.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&memory))); ok != 0 {
		host.TotalRAMGB = float64(memory.TotalPhys) / (1 << 30)
		host.AvailableRAMGB = float64(memory.AvailPhys) / (1 << 30)
	}
	probe, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	cmd := powerShell(probe, `[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
$gpus = Get-CimInstance Win32_VideoController | ForEach-Object {
    $kind = switch -Regex ($_.Name) {
        'GeForce|Quadro|RTX|Radeon (RX|PRO)|Arc (Pro |[AB][0-9]{3})' { 'discrete'; break }
        'UHD Graphics|Iris|Intel.*Graphics|Radeon.*Graphics' { 'integrated'; break }
        default { 'unknown' }
    }
    @{ name = $_.Name; kind = $kind; compat = '' }
}
ConvertTo-Json -InputObject @($gpus) -Compress`)
	if raw, err := cmd.Output(); err == nil {
		var gpus []GPU
		if err := json.Unmarshal(raw, &gpus); err == nil {
			host.GPUs = gpus
		}
	}
}

func powerShell(ctx context.Context, script string) *exec.Cmd {
	path := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, path, "-NoLogo", "-NoProfile", "-NonInteractive", "-STA", "-Command", script)
	configureCmd(cmd)
	return cmd
}

func PickPath(ctx context.Context, req PickRequest) (PickResult, error) {
	cmd := powerShell(ctx, `[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Windows.Forms
$title = $env:GOLDENGATE_PICK_TITLE
$initial = $env:GOLDENGATE_PICK_INITIAL
$owner = New-Object Windows.Forms.Form
$owner.ShowInTaskbar = $false
$owner.TopMost = $true
$owner.Opacity = 0
$owner.Show()
if ($env:GOLDENGATE_PICK_KIND -eq 'dir') {
    $dialog = New-Object Windows.Forms.FolderBrowserDialog
    $dialog.Description = $title
    if ($initial) { $dialog.SelectedPath = $initial }
    if ($dialog.ShowDialog($owner) -eq [Windows.Forms.DialogResult]::OK) {
        [Console]::Write($dialog.SelectedPath)
    }
} else {
    $dialog = New-Object Windows.Forms.OpenFileDialog
    $dialog.Title = $title
    if ($env:GOLDENGATE_PICK_FILTER) { $dialog.Filter = $env:GOLDENGATE_PICK_FILTER }
    if ([IO.Directory]::Exists($initial)) {
        $dialog.InitialDirectory = $initial
    } elseif ($initial) {
        $dialog.InitialDirectory = [IO.Path]::GetDirectoryName($initial)
        $dialog.FileName = [IO.Path]::GetFileName($initial)
    }
    if ($dialog.ShowDialog($owner) -eq [Windows.Forms.DialogResult]::OK) {
        [Console]::Write($dialog.FileName)
    }
}
$dialog.Dispose()
$owner.Dispose()`)
	cmd.Env = ApplyEnvChanges(cmd.Environ(), map[string]string{
		"GOLDENGATE_PICK_KIND": req.Kind, "GOLDENGATE_PICK_TITLE": req.Title,
		"GOLDENGATE_PICK_INITIAL": req.InitialPath, "GOLDENGATE_PICK_FILTER": req.Filter,
	}, nil)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return PickResult{}, fmt.Errorf("open Windows path picker: %w: %s", err, strings.TrimSpace(string(raw)))
	}
	if len(raw) == 0 {
		return PickResult{Canceled: true}, nil
	}
	path := string(raw)
	return PickResult{Path: path, Name: filepath.Base(path)}, nil
}
