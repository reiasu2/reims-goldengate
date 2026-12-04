package workflow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/sidecar"
)

func (w *Workflow) build(ctx context.Context, op *operation, args buildArgs) (result sidecar.VMImportResult, err error) {
	req := args.importRequest(op.state.OperationID)
	data := w.host.DataDir()
	if data == "" {
		return result, errors.New("the host did not provide the plugin data directory")
	}
	cache := filepath.Join(data, "cache")
	sizeGiB := int64(goldengate.MinTargetDiskGiB)
	if args.DiskSizeGiB != nil {
		sizeGiB = int64(*args.DiskSizeGiB)
	}
	opts := goldengate.BuildOptions{
		Name: args.Name, Dir: data, WorkDir: data, DonorVM: args.DonorRef.Name, DownloadIPSW: bool(args.DownloadIPSW),
		DiskSize: strconv.FormatInt(sizeGiB, 10) + "G", AllowUnsignedRelease: bool(args.AllowUnsignedRelease),
	}
	for _, asset := range w.manifest.SystemAssets {
		switch asset.ID {
		case "kdk":
			opts.KDKPath = filepath.Join(cache, asset.Name)
		case "restore-ipsw":
			if !opts.DownloadIPSW {
				opts.IPSWPath = filepath.Join(cache, asset.Name)
			}
		}
	}
	for _, pick := range []struct {
		id, purpose string
		path        *string
	}{
		{args.IPSWID, "", &opts.IPSWPath}, {args.KDKID, "", &opts.KDKPath},
		{args.ReleaseManifestID, "", &opts.ReleaseManifestPath}, {args.ReleaseSigID, "", &opts.ReleaseSignaturePath},
		{args.WorkDirID, "work", &opts.WorkDir}, {args.TargetDirID, "target", &opts.Dir},
	} {
		if pick.id == "" {
			continue
		}
		file, err := w.host.ResolvePickedFile(ctx, sidecar.ResolvePickedFileRequest{ID: pick.id, OperationID: req.OperationID})
		if err != nil {
			return result, err
		}
		if file.Purpose != pick.purpose || file.IsDir != (pick.purpose != "") {
			return result, fmt.Errorf("file handle %q has a different purpose", pick.id)
		}
		*pick.path = file.Path
	}
	if err := w.validateBuild(opts); err != nil {
		return result, err
	}
	capabilities, err := w.host.RuntimeCapabilities(ctx)
	if err != nil {
		return result, err
	}
	if !capabilities.Supported {
		return result, fmt.Errorf("Golden Gate runtime unavailable: %s", capabilities.Reason)
	}
	if req.InjectReimsGPU && !capabilities.PrebuiltKextsReady {
		return result, fmt.Errorf("Reims GPU kexts unavailable: %s", capabilities.PrebuiltKextsReason)
	}
	files, err := goldengate.PrepareInputs(ctx, opts, cache, w.manifest, func(event goldengate.ProgressEvent) {
		w.progress(ctx, op, event.Step, event.Percent/5, event.Message)
	})
	if err != nil {
		return result, err
	}
	workspace, err := os.MkdirTemp(data, "goldengate-")
	if err != nil {
		return result, err
	}
	defer func() {
		if cleanupErr := os.RemoveAll(workspace); cleanupErr != nil {
			if result.Ref.Name == "" {
				err = errors.Join(err, cleanupErr)
			} else {
				fmt.Fprintln(os.Stderr, "Clean up Golden Gate workspace:", cleanupErr)
			}
		}
	}()
	w.progress(ctx, op, goldengate.StepPrepare, 25, "Starting the isolated donor session")
	session, err := hostWork(ctx, w, op, func(ctx context.Context) (sidecar.DonorSessionStartResult, error) {
		return w.host.StartDonorSession(ctx, sidecar.DonorSessionStartRequest{
			OperationID: req.OperationID, Ref: args.DonorRef, SizeGiB: sizeGiB,
			WorkDirID: args.WorkDirID, SSHUser: strings.TrimSpace(args.SSHUser),
		})
	})
	if err != nil {
		return result, err
	}
	op.sessionID = session.SessionID
	readyCtx, cancelReady := context.WithTimeout(ctx, 5*time.Minute)
	ssh, err := w.waitDonor(readyCtx, session.SessionID)
	cancelReady()
	if err != nil {
		return result, err
	}
	w.progress(ctx, op, goldengate.StepPrepare, 30, "Waiting for donor SSH")
	archive := filepath.Join(workspace, "EFI.tar.gz")
	if err := w.assembleEFI(ctx, op, opts, ssh, workspace, archive, files); err != nil {
		return result, err
	}
	w.progress(ctx, op, goldengate.StepUpload, 90, "Finalizing the donor disk and EFI")
	disk, err := hostWork(ctx, w, op, func(ctx context.Context) (sidecar.DonorSessionStopResult, error) {
		return w.host.StopDonorSession(ctx, sidecar.DonorSessionStopRequest{SessionID: session.SessionID, Outcome: "complete"})
	})
	if err != nil {
		return result, err
	}
	efi := filepath.Join(workspace, "boot")
	if err := goldengate.ExtractEFI(ctx, archive, efi); err != nil {
		return result, err
	}
	if err := goldengate.ValidateEFITree(efi); err != nil {
		return result, err
	}
	if err := goldengate.EnsureAPFSConfigInEFI(efi); err != nil {
		return result, err
	}
	req.DiskID, req.DonorRef = disk.DiskID, &args.DonorRef
	req.SourceIPSWName = filepath.Base(files["restore-ipsw"])
	if req.InjectReimsGPU {
		openCore, err := hostWork(ctx, w, op, func(ctx context.Context) (sidecar.BuildOpenCoreResult, error) {
			return w.host.BuildOpenCore(ctx, sidecar.BuildOpenCoreRequest{OperationID: req.OperationID, EFIPath: efi, InjectReimsGPU: true})
		})
		if err != nil {
			return result, err
		}
		req.OpenCoreID = openCore.ArtifactID
	} else {
		req.EFIPath = efi
	}
	w.progress(ctx, op, goldengate.StepUpload, 95, "Importing Golden Gate disk and OpenCore")
	return hostWork(ctx, w, op, func(ctx context.Context) (sidecar.VMImportResult, error) {
		return w.host.ImportVM(ctx, req)
	})
}

func (w *Workflow) waitDonor(ctx context.Context, id string) (sidecar.DonorSSH, error) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		status, err := w.host.DonorSessionStatus(ctx, sidecar.DonorSessionStatusRequest{SessionID: id})
		if err != nil {
			return sidecar.DonorSSH{}, err
		}
		switch status.State {
		case "ready":
			if status.SSH == nil || status.SSH.Host != "127.0.0.1" || status.SSH.Port <= 0 || status.SSH.Port > 65535 || status.SSH.User == "" {
				return sidecar.DonorSSH{}, errors.New("the host returned an invalid donor SSH endpoint")
			}
			return *status.SSH, nil
		case "starting":
			select {
			case <-ctx.Done():
				return sidecar.DonorSSH{}, ctx.Err()
			case <-ticker.C:
			}
		default:
			return sidecar.DonorSSH{}, fmt.Errorf("donor session %s: %s", status.State, status.Error)
		}
	}
}

func (w *Workflow) assembleEFI(ctx context.Context, op *operation, opts goldengate.BuildOptions, ssh sidecar.DonorSSH,
	workspace, archive string, files map[string]string,
) (err error) {
	restoreByHash := make(map[string]string)
	for _, asset := range w.manifest.SystemAssets {
		if asset.ID == "restore-ipsw" {
			restoreByHash[asset.SHA256] = files[asset.ID]
		}
	}
	bridge, err := goldengate.StartLoopbackBridge(goldengate.BridgeOptions{
		Files: files, FilesBySHA256: restoreByHash, EFIDestPath: archive,
		OnProgress: func(event goldengate.ProgressEvent) {
			percent := clampPercent(event.Percent)
			switch event.Step {
			case goldengate.StepDownload, goldengate.StepPrepare:
				w.progress(ctx, op, goldengate.StepPrepare, 30+percent/5, event.Message)
			case goldengate.StepAssemble:
				w.progress(ctx, op, event.Step, 50+percent/4, event.Message)
			case goldengate.StepUpload, goldengate.StepComplete:
				w.progress(ctx, op, goldengate.StepUpload, 75+percent/10, event.Message)
			}
		},
	})
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if closeErr := bridge.Close(closeCtx); ctx.Err() == nil {
			err = errors.Join(err, closeErr)
		}
	}()
	var releaseAssets []string
	for _, key := range slices.Sorted(maps.Keys(files)) {
		if name, ok := strings.CutPrefix(key, goldengate.ReleaseAssetKeyPrefix); ok {
			releaseAssets = append(releaseAssets, name)
		}
	}
	if err := w.assemble(ctx, ssh, workspace, goldengate.DonorAssemblyScript(bridge, opts, releaseAssets...)); err != nil {
		return err
	}
	select {
	case <-bridge.Uploaded:
		return nil
	default:
		return errors.New("donor assembly completed without uploading the EFI")
	}
}

func clampPercent(percent int) int { return min(max(percent, 0), 100) }

func assembleOverSSH(ctx context.Context, ssh sidecar.DonorSSH, workspace, script string) error {
	exe, err := exec.LookPath("ssh")
	if err != nil {
		return fmt.Errorf("OpenSSH client not found in PATH: %w", err)
	}
	boot, cancel := context.WithTimeout(ctx, 5*time.Minute)
	err = waitSSH(boot, ssh)
	cancel()
	if err != nil {
		return fmt.Errorf("wait for donor SSH: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=accept-new",
		"-o", "UserKnownHostsFile=known_hosts", "-p", strconv.Itoa(ssh.Port), "-l", ssh.User, ssh.Host, "/bin/bash -s")
	configureSSH(cmd)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = workspace, strings.NewReader(script), os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("assemble Golden Gate in donor: %w", errors.Join(ctx.Err(), err))
	}
	return nil
}
