package goldengate

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const maxEFIUploadBytes = 256 << 20

type BridgeOptions struct {
	TargetBuild      string
	GeneratedCache   string
	Files            map[string]string
	PSP              *PreparedPSP
	ReleaseRoot      *os.Root
	ReleaseMetadata  map[string][]byte
	FilesBySHA256    map[string]string
	EFIDestPath      string
	OnProgress       func(ProgressEvent)
	DonorCache       *os.Root
	DonorAssets      map[string]DonorAsset
	OperationID      string
	OnToolProvenance func(ToolProvenance) error
}

type LoopbackBridge struct {
	Addr     string
	Token    string
	Uploaded <-chan struct{}

	generated   *generatedSession
	donorAssets map[string]DonorAsset
	server      *http.Server
	cancel      context.CancelFunc
	done        chan struct{}
	serveErr    error
}

func StartLoopbackBridge(ctx context.Context, opts BridgeOptions) (*LoopbackBridge, error) {
	if opts.TargetBuild == "" {
		opts.TargetBuild = DefaultBuild
	}
	if _, ok := VersionForBuild(opts.TargetBuild); !ok {
		return nil, fmt.Errorf("unsupported Golden Gate build %q", opts.TargetBuild)
	}
	if opts.EFIDestPath == "" {
		return nil, errors.New("EFI destination path is required")
	}
	var tokenBytes [32]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return nil, fmt.Errorf("generate bridge token: %w", err)
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tokenBytes[:])
	auth := []byte("Bearer " + token)
	files := maps.Clone(opts.Files)
	donorAssets := maps.Clone(opts.DonorAssets)
	releaseMetadata := maps.Clone(opts.ReleaseMetadata)
	mirrored := maps.Clone(opts.FilesBySHA256)
	uploaded := make(chan struct{})
	var uploadMu sync.Mutex
	var toolMu sync.Mutex
	var toolsPosted bool

	mux := http.NewServeMux()
	var generated *generatedSession
	if opts.GeneratedCache != "" && opts.ReleaseRoot == nil && files["hao-release"] == "" {
		generated, err = startGeneratedSession(opts.GeneratedCache, opts.TargetBuild, files)
		if err != nil {
			listener.Close()
			return nil, err
		}
		mux.HandleFunc("POST /generated-inputs/resolve", generated.resolve)
		mux.HandleFunc("GET /generated-inputs/{name}", generated.get)
		mux.HandleFunc("POST /generated-inputs", generated.upload)
		mux.HandleFunc("POST /final-binder-record", generated.finalBinder)
		if opts.OnToolProvenance != nil {
			mux.HandleFunc("POST /tool-provenance", func(w http.ResponseWriter, r *http.Request) {
				var record ToolProvenance
				if err := readGeneratedJSON(w, r, 256<<10, &record); err != nil {
					generatedHTTPError(w, err)
					return
				}
				if err := record.validate(opts.OperationID, opts.TargetBuild); err != nil {
					http.Error(w, "GG_TOOL_PIN: "+err.Error(), http.StatusBadRequest)
					return
				}
				toolMu.Lock()
				defer toolMu.Unlock()
				if toolsPosted {
					http.Error(w, "tool provenance already recorded", http.StatusConflict)
					return
				}
				if err := opts.OnToolProvenance(record); err != nil {
					http.Error(w, "could not persist tool provenance", http.StatusInternalServerError)
					return
				}
				toolsPosted = true
				w.WriteHeader(http.StatusNoContent)
			})
		}
	}
	serveFile := func(w http.ResponseWriter, r *http.Request, path string, ok bool, releaseName string) {
		if !ok {
			http.NotFound(w, r)
			return
		}
		var file *os.File
		var err error
		if r.PathValue("key") == pspID {
			file, err = opts.PSP.open()
		} else if releaseName == "" {
			if generated != nil && slices.ContainsFunc(sourceInputs[:len(sourceInputs)-1], func(input struct{ Key, Filename string }) bool {
				return filepath.Base(path) == input.Filename
			}) {
				root, openErr := os.OpenRoot(filepath.Dir(path))
				if openErr != nil {
					http.Error(w, openErr.Error(), http.StatusInternalServerError)
					return
				}
				defer root.Close()
				file, err = openLocalReleaseAsset(root, filepath.Base(path))
			} else {
				file, err = os.Open(path)
			}
		} else {
			file, err = openLocalReleaseAsset(opts.ReleaseRoot, releaseName)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if !stat.Mode().IsRegular() {
			http.Error(w, "asset is not a regular file", http.StatusInternalServerError)
			return
		}
		http.ServeContent(w, r, stat.Name(), stat.ModTime(), file)
	}
	mux.HandleFunc("GET /files/{key}", func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		if opts.TargetBuild == Build273 && key == "hao-runtime" {
			http.ServeContent(w, r, "guest_runtime273.tar.gz", time.Time{}, bytes.NewReader(runtime273Archive))
			return
		}
		if asset, ok := donorAssets[key]; ok {
			file, err := asset.open(opts.DonorCache)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			defer file.Close()
			http.ServeContent(w, r, asset.name, asset.info.ModTime(), file)
			return
		}
		path, ok := files[key]
		if raw, exists := releaseMetadata[key]; exists && ok && key != pspID {
			http.ServeContent(w, r, filepath.Base(path), time.Time{}, bytes.NewReader(raw))
			return
		}
		var releaseName string
		if opts.ReleaseRoot != nil {
			if name, found := strings.CutPrefix(key, ReleaseAssetKeyPrefix); found {
				releaseName = name
			}
		}
		serveFile(w, r, path, ok, releaseName)
	})
	mux.HandleFunc("GET /{token}/sha256/{digest}", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.PathValue("token")), []byte(token)) != 1 {
			http.NotFound(w, r)
			return
		}
		path, ok := mirrored[r.PathValue("digest")]
		serveFile(w, r, path, ok, "")
	})
	mux.HandleFunc("POST /progress", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if _, tooLarge := errors.AsType[*http.MaxBytesError](err); tooLarge {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var event ProgressEvent
		if err := json.Unmarshal(body, &event); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if opts.OnProgress != nil {
			opts.OnProgress(event)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /session-lifetime", func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	mux.HandleFunc("POST /upload-efi", func(w http.ResponseWriter, r *http.Request) {
		if generated != nil {
			toolMu.Lock()
			toolReady := opts.OnToolProvenance == nil || toolsPosted
			toolMu.Unlock()
			if !toolReady {
				http.Error(w, "GG_TOOL_PIN: tool provenance required before EFI", http.StatusConflict)
				return
			}
			generated.mu.Lock()
			ready := generated.final != nil
			generated.mu.Unlock()
			if !ready {
				http.Error(w, "GG_FINAL_BIND: final binder record required before EFI", http.StatusConflict)
				return
			}
		}
		if r.ContentLength > maxEFIUploadBytes {
			http.Error(w, "EFI archive exceeds 256 MiB", http.StatusRequestEntityTooLarge)
			return
		}
		uploadMu.Lock()
		defer uploadMu.Unlock()
		select {
		case <-uploaded:
			http.Error(w, "EFI archive already uploaded", http.StatusConflict)
			return
		default:
		}
		err := writeAtomic(opts.EFIDestPath, func(dst io.Writer) error {
			_, err := io.Copy(dst, http.MaxBytesReader(w, r.Body, maxEFIUploadBytes))
			if err != nil {
				return err
			}
			return r.Context().Err()
		})
		if err != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		close(uploaded)
		w.WriteHeader(http.StatusNoContent)
	})

	bridgeCtx, cancel := context.WithCancel(ctx)
	server := &http.Server{
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return bridgeCtx },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Canceling an HTTP request context alone cannot unblock a socket read.
			controller := http.NewResponseController(w)
			interrupted := make(chan struct{})
			stop := context.AfterFunc(bridgeCtx, func() {
				controller.SetReadDeadline(time.Now())
				controller.SetWriteDeadline(time.Now())
				close(interrupted)
			})
			defer func() {
				if !stop() {
					<-interrupted
				}
			}()
			if _, pattern := mux.Handler(r); pattern == "GET /{token}/sha256/{digest}" {
				mux.ServeHTTP(w, r)
				return
			}
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), auth) != 1 {
				w.Header().Set("WWW-Authenticate", "Bearer")
				http.Error(w, "invalid bridge token", http.StatusUnauthorized)
				return
			}
			mux.ServeHTTP(w, r)
		}),
	}
	bridge := &LoopbackBridge{
		Addr: listener.Addr().String(), Token: token, Uploaded: uploaded,
		generated: generated, donorAssets: donorAssets, server: server, cancel: cancel, done: make(chan struct{}),
	}
	go func() {
		defer close(bridge.done)
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			bridge.serveErr = err
		}
	}()
	return bridge, nil
}

func (b *LoopbackBridge) URL() string { return "http://" + b.Addr }

func (b *LoopbackBridge) GuestURL() string {
	return "http://10.0.2.2:" + b.Addr[len("127.0.0.1:"):]
}

func (b *LoopbackBridge) Close(ctx context.Context) error {
	b.cancel()
	err := b.server.Shutdown(ctx)
	if err != nil {
		err = errors.Join(err, b.server.Close())
	}
	<-b.done
	if b.generated != nil {
		err = errors.Join(err, b.generated.close())
	}
	return errors.Join(err, b.serveErr)
}

func writeAtomic(path string, write func(io.Writer) error) (err error) {
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(file.Name()))
		}
	}()
	if err := errors.Join(write(file), file.Close()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return os.Rename(file.Name(), path)
}
