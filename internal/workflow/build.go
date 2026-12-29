package workflow

import (
	"context"
	"errors"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/reims-go/reims-goldengate/internal/goldengate"
	"github.com/reims-go/reims-goldengate/internal/reimsenv"
)

func (w *Workflow) build(ctx context.Context, op *operation, args buildArgs, manifest goldengate.Manifest) (result goldengate.BuildResult, err error) {
	identity, err := localSSHIdentity(args.SSHKeyPath)
	if err != nil {
		return result, err
	}
	rt, settings, err := w.runtime(args.DataRoot)
	if err != nil {
		return result, err
	}
	if err := rt.Check(ctx); err != nil {
		return result, err
	}
	req := args.importRequest()
	if req.InjectReimsGPU {
		source, err := rt.PrepareKexts(ctx)
		if err != nil {
			return result, err
		}
		req.RuntimeKexts = &source
	}
	data := filepath.Dir(op.store.dir)
	cache := filepath.Join(data, "cache")
	size := int64(goldengate.MinTargetDiskGiB)
	if args.DiskSizeGiB != nil {
		size = int64(*args.DiskSizeGiB)
	}
	opts := goldengate.BuildOptions{
		TargetBuild: args.TargetBuild,
		Name:        args.Name, Dir: req.TargetDir, WorkDir: args.WorkDir, CacheDir: cache, DonorVM: args.DonorName,
		DownloadIPSW: bool(args.DownloadIPSW), IPSWPath: args.IPSWPath, KDKPath: args.KDKPath,
		DiskSize: strconv.FormatInt(size, 10) + "G", AllowUnsignedRelease: bool(args.AllowUnsignedRelease),
		ReleaseManifestPath: args.ReleaseManifestPath, ReleaseSignaturePath: args.ReleaseSignaturePath,
	}
	if opts.Dir == "" {
		opts.Dir = filepath.Join(rt.DataDir, "vms", args.Name)
	}
	if opts.WorkDir == "" {
		opts.WorkDir = data
	}
	for _, path := range []*string{&opts.WorkDir, &opts.Dir, &opts.IPSWPath, &opts.KDKPath, &opts.ReleaseManifestPath, &opts.ReleaseSignaturePath} {
		if err := absolutePath(path); err != nil {
			return result, err
		}
	}
	if args.TargetDir != "" {
		req.TargetDir = opts.Dir
	}
	if opts.KDKPath == "" {
		opts.KDKPath = goldengate.CachedKDKPath(cache, manifest)
	}
	for _, asset := range manifest.SystemAssets {
		if asset.ID == "restore-ipsw" && !opts.DownloadIPSW && opts.IPSWPath == "" {
			opts.IPSWPath = filepath.Join(cache, asset.Name)
		}
	}
	opts.CacheMissingBytes = goldengate.MissingBuildCacheBytes(opts, manifest)
	if err := w.validateBuild(opts); err != nil {
		return result, err
	}
	opts.WorkDir, err = filepath.EvalSymlinks(opts.WorkDir)
	if err != nil {
		return result, err
	}
	inputs, err := goldengate.PrepareInputs(ctx, opts, cache, manifest, func(event goldengate.ProgressEvent) {
		w.progress(op, event.Step, event.Percent/5, event.Message)
	})
	if err != nil {
		return result, err
	}
	defer inputs.Close()
	workspace, err := os.MkdirTemp(opts.WorkDir, "goldengate-")
	if err != nil {
		return result, err
	}
	defer func() {
		if cleanup := os.RemoveAll(workspace); cleanup != nil {
			if result.Name == "" {
				err = errors.Join(err, cleanup)
			} else {
				log.Printf("clean up Golden Gate build workspace: %v", cleanup)
			}
		}
	}()
	if err := os.WriteFile(filepath.Join(workspace, goldengate.WorkspaceMarker), nil, 0o600); err != nil {
		return result, err
	}
	w.progress(op, goldengate.StepPrepare, 25, "Starting the isolated donor session")
	session, err := rt.StartDonor(ctx, settings, args.DonorName, args.SSHUser, workspace, size)
	if err != nil {
		return result, err
	}
	archive := filepath.Join(workspace, "EFI.tar.gz")
	session.SSH.IdentityFile = identity
	opts.DonorMarkers = session.Markers
	efi := filepath.Join(workspace, "boot")
	w.progress(op, goldengate.StepPrepare, 30, "Waiting for donor SSH")
	donorCtx, cancelDonor := context.WithCancelCause(session.Context)
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-donorCtx.Done():
				return
			case <-tick.C:
				if err := session.CheckPanic(); err != nil {
					cancelDonor(err)
					return
				}
				if err := goldengate.CheckDonorHostSpace(workspace); err != nil {
					cancelDonor(err)
					return
				}
			}
		}
	}()
	assemblyErr := w.assembleEFI(donorCtx, op, opts, session.SSH, workspace, archive, efi, cache, manifest, inputs, func() error {
		w.progress(op, goldengate.StepUpload, 90, "Finalizing the donor disk and EFI")
		return session.Finish(ctx)
	})
	if cause := context.Cause(donorCtx); cause != nil && !errors.Is(cause, context.Canceled) {
		assemblyErr = errors.Join(cause, assemblyErr)
	} else if assemblyErr != nil && donorCtx.Err() == nil {
		// SSH may disconnect before the next serial check.
		assemblyErr = errors.Join(session.CheckPanic(), assemblyErr)
	}
	cancelDonor(nil)
	<-monitorDone
	if err := errors.Join(assemblyErr, session.Close()); err != nil {
		return result, err
	}
	req.DiskPath, req.EFIDir, req.DonorName, req.IPSWPath = session.Disk, efi, args.DonorName, inputs.Files["restore-ipsw"]
	req.OwnedBuiltDisk, req.BuiltDiskSizeGiB = true, size
	if req.ShowBootMenu == nil {
		req.ShowBootMenu = new(bool)
	}
	w.progress(op, goldengate.StepUpload, 95, "Importing Golden Gate disk and OpenCore")
	return rt.Import(ctx, req)
}

func (w *Workflow) assembleEFI(ctx context.Context, op *operation, opts goldengate.BuildOptions, ssh reimsenv.DonorSSH,
	workspace, archive, efi, cache string, manifest goldengate.Manifest, inputs goldengate.PreparedInputs, finish func() error,
) (err error) {
	files := inputs.Files
	restoreByHash := make(map[string]string)
	for _, asset := range manifest.SystemAssets {
		if asset.ID == "restore-ipsw" {
			restoreByHash[asset.SHA256] = files[asset.ID]
		}
	}
	generatedCache := ""
	var publishTools func(goldengate.ToolProvenance) error
	if opts.ReleaseManifestPath == "" {
		generatedCache = cache
		publishTools = func(record goldengate.ToolProvenance) error {
			op.mu.Lock()
			defer op.mu.Unlock()
			op.record.ToolProvenance = &record
			return op.publish()
		}
	}
	opts.OperationID = op.id
	bridgeCtx, cancelBridge := context.WithCancel(ctx)
	defer cancelBridge()
	bridge, err := goldengate.StartLoopbackBridge(bridgeCtx, goldengate.BridgeOptions{
		TargetBuild: opts.TargetBuild,
		DonorCache:  inputs.DonorCache, DonorAssets: inputs.DonorAssets,
		OperationID: op.id, OnToolProvenance: publishTools,
		GeneratedCache: generatedCache, Files: files, PSP: inputs.PSP, ReleaseRoot: inputs.ReleaseRoot, ReleaseMetadata: inputs.ReleaseMetadata,
		FilesBySHA256: restoreByHash, EFIDestPath: archive,
		OnProgress: func(event goldengate.ProgressEvent) {
			w.donorBridgeProgress(op, event)
		},
	})
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		err = errors.Join(err, bridge.Close(closeCtx))
	}()
	var releaseAssets []string
	for _, key := range slices.Sorted(maps.Keys(files)) {
		if name, ok := strings.CutPrefix(key, goldengate.ReleaseAssetKeyPrefix); ok {
			releaseAssets = append(releaseAssets, name)
		}
	}
	var donor donorProgress
	assemblyErr := w.assemble(ctx, ssh, workspace, goldengate.DonorAssemblyScript(bridge, opts, releaseAssets...), func(line string) {
		if stage, ok := donor.logStage(line); ok {
			w.updateProgress(op, stage.step, stage.percent, "", stage.label)
		}
	})
	if assemblyErr != nil {
		cancelBridge()
	}
	if record := bridge.FinalBinder(); record != nil {
		op.mu.Lock()
		op.record.FinalBinder = record
		recordErr := op.publish()
		op.mu.Unlock()
		assemblyErr = errors.Join(assemblyErr, recordErr)
	}
	if assemblyErr != nil {
		return assemblyErr
	}
	select {
	case <-bridge.Uploaded:
	default:
		return errors.New("donor assembly completed without uploading the EFI")
	}
	if err := goldengate.ExtractEFI(ctx, archive, efi); err != nil {
		return err
	}
	if err := goldengate.ValidateEFITree(efi); err != nil {
		return err
	}
	if err := finish(); err != nil {
		return err
	}
	w.progress(op, goldengate.StepUpload, 92, "Checking the exported EFI and committing verified repair inputs")
	return bridge.VerifyAndCommit(op.ctx, efi)
}

func clampPercent(percent int) int { return min(max(percent, 0), 100) }
