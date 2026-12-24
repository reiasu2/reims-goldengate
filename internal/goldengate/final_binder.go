package goldengate

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type finalEFIManifest struct {
	KernelCollectionSHA string            `json:"kernel_collection_sha256"`
	Build               string            `json:"os_build"`
	Files               map[string]string `json:"files"`
}

type StorageDriversRecord struct {
	AppleVirtIO  bool `json:"appleVirtIO"`
	IONVMeFamily bool `json:"ioNVMeFamily"`
}

type FinalBinderRecord struct {
	Schema           int                   `json:"schema"`
	SourceMode       string                `json:"source_mode"`
	Fingerprint      string                `json:"fingerprint"`
	BootKCSHA        string                `json:"boot_kc_sha256"`
	BootKCUUID       string                `json:"boot_kc_uuid"`
	KernelUUID       string                `json:"kernel_uuid"`
	ReferenceMode    string                `json:"reference_mode"`
	ReferenceReason  string                `json:"reference_reason"`
	Mode             string                `json:"mode"`
	Recipe           string                `json:"recipe"`
	Restamped        bool                  `json:"restamped"`
	TableSHA         string                `json:"table_sha256"`
	UnsignedKextSHA  string                `json:"pre_signature_kext_sha256"`
	SignedKextSHA    string                `json:"signed_kext_sha256"`
	TargetDiskUUID   string                `json:"target_disk_uuid,omitempty"`
	TargetGroupUUID  string                `json:"target_volume_group_uuid,omitempty"`
	StorageDrivers   *StorageDriversRecord `json:"storageDrivers,omitempty"`
	UpstreamManifest finalEFIManifest      `json:"upstream_manifest"` // Full ESP export before delivery changes.
	DeliveryManifest finalEFIManifest      `json:"delivery_manifest"` // Files in the uploaded EFI archive.
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (rec FinalBinderRecord) validate(build string) error {
	recipe := kernelRecipes[build]
	if rec.Schema != 1 || !isSHA(rec.BootKCSHA) || rec.KernelUUID != recipe.uuid ||
		len(rec.BootKCUUID) != 32 || !isSHA(rec.BootKCUUID+rec.BootKCUUID) ||
		rec.Recipe != recipe.path || !isSHA(rec.UnsignedKextSHA) || !isSHA(rec.SignedKextSHA) ||
		(rec.Restamped && (rec.Mode != "binder-only" || !isSHA(rec.TableSHA))) ||
		(!rec.Restamped && rec.UnsignedKextSHA != rec.SignedKextSHA) {
		return errors.New("invalid final BootKC, recipe or kext signature record")
	}
	if (rec.TargetDiskUUID != "" || rec.TargetGroupUUID != "") &&
		(!uuidPattern.MatchString(rec.TargetDiskUUID) || !uuidPattern.MatchString(rec.TargetGroupUUID)) {
		return errors.New("invalid target GPT or APFS group UUID")
	}
	switch rec.Mode {
	case "binder":
		if rec.ReferenceMode != "exact-reference" && rec.ReferenceMode != "verified-metadata-baseline" &&
			rec.ReferenceMode != "verified-referenced-members" || rec.ReferenceReason != "" {
			return errors.New("missing successful reference binding")
		}
	case "binder-only":
		if rec.ReferenceMode != "rejected" || rec.ReferenceReason == "" || len(rec.ReferenceReason) > 16384 {
			return errors.New("missing reference binding refusal")
		}
	default:
		return errors.New("expected binder or binder-only for " + build)
	}
	for _, manifest := range []finalEFIManifest{rec.UpstreamManifest, rec.DeliveryManifest} {
		if manifest.Build != build || manifest.KernelCollectionSHA != rec.BootKCSHA ||
			!isSHA(manifest.Files["EFI/OC/config.plist"]) {
			return errors.New("EFI manifest does not describe the final collection")
		}
	}
	seen := map[string]bool{}
	for name, digest := range rec.DeliveryManifest.Files {
		fold := strings.ToLower(name)
		parts := strings.Split(name, "/")
		if len(parts) < 2 || parts[0] != "EFI" || seen[fold] || !isSHA(digest) {
			return fmt.Errorf("invalid EFI manifest member %q", name)
		}
		for _, part := range parts {
			if !validReleaseFilename(part) || part == ".." {
				return fmt.Errorf("invalid EFI manifest member %q", name)
			}
		}
		seen[fold] = true
	}
	if rec.UpstreamManifest.Files[commpageBinary] != rec.UnsignedKextSHA ||
		rec.DeliveryManifest.Files[commpageBinary] != rec.SignedKextSHA {
		return errors.New("IntelCommpage digest differs from the EFI manifest")
	}
	return nil
}

func (s *generatedSession) finalBinder(w http.ResponseWriter, r *http.Request) {
	var record FinalBinderRecord
	if err := readGeneratedJSON(w, r, maxGeneratedJSON, &record); err != nil {
		generatedHTTPError(w, err)
		return
	}
	if err := record.validate(s.build); err != nil {
		generatedHTTPError(w, fmt.Errorf("GG_FINAL_BIND: %w", err))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.resolving || s.uploading || s.final != nil {
		http.Error(w, "GG_FINAL_BIND: final record already accepted", http.StatusConflict)
		return
	}
	valid := false
	switch record.SourceMode {
	case "manual-r44":
		valid = s.build == DefaultBuild && s.key == "" && record.Fingerprint == "" && len(s.manual) == len(generatedPins)
	case "generated-candidate":
		valid = s.hit && s.staged == "" && record.Fingerprint == s.key
	case "on-donor":
		valid = s.staged != "" && record.Fingerprint == s.key
	}
	if !valid {
		generatedHTTPError(w, errors.New("GG_FINAL_BIND: final record does not match this assembly's input group"))
		return
	}
	s.final = &record
	w.WriteHeader(http.StatusNoContent)
}

// FinalBinder returns the bounded diagnostic record for this operation.
func (b *LoopbackBridge) FinalBinder() *FinalBinderRecord {
	if b.generated == nil {
		return nil
	}
	b.generated.mu.Lock()
	defer b.generated.mu.Unlock()
	return b.generated.final
}

func (b *LoopbackBridge) VerifyAndCommit(ctx context.Context, efi string) error {
	s := b.generated
	if s == nil {
		return nil
	}
	select {
	case <-b.Uploaded:
	default:
		return errors.New("GG_FINAL_BIND: exported EFI has not been uploaded")
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("GG_GENERATED_UPLOAD: session closed")
	}
	final := s.final
	cache := s.cache
	manual := maps.Clone(s.manual)
	staged := s.staged
	key := s.key
	rejectedCandidate := s.rejectedCandidate
	basePath := s.base.Name()
	s.mu.Unlock()

	if final == nil {
		return errors.New("GG_FINAL_BIND: donor did not return a final binder record")
	}
	root, err := os.OpenRoot(efi)
	if err != nil {
		return err
	}
	defer root.Close()
	actual := make(map[string]string)
	err = fs.WalkDir(root.FS(), ".", func(name string, member fs.DirEntry, err error) error {
		if err != nil || member.IsDir() {
			return err
		}
		if _, ok := final.DeliveryManifest.Files[name]; !ok {
			return fmt.Errorf("unlisted EFI member %q", name)
		}
		f, err := openLocalReleaseAsset(root, name)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, downloadReader{ctx, f}); err != nil {
			return err
		}
		actual[name] = fmt.Sprintf("%x", h.Sum(nil))
		return nil
	})
	if err != nil || !maps.Equal(actual, final.DeliveryManifest.Files) {
		return errors.Join(errors.New("GG_FINAL_BIND: uploaded EFI differs from delivery manifest"), err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if final.SourceMode == "manual-r44" {
		return rememberManualGroup(cache, manual)
	}
	if staged == "" {
		return nil
	}
	existingValid := false
	if !rejectedCandidate {
		if checkBase, err := os.OpenRoot(basePath); err == nil {
			if groupRoot, err := openGeneratedDir(checkBase, key); err == nil {
				existingValid = validateGenerated(ctx, groupRoot, key, s.build, true) == nil
				_ = groupRoot.Close()
			}
			_ = checkBase.Close()
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return errors.New("GG_GENERATED_UPLOAD: session closed")
	}
	if s.staged == "" || s.staged != staged || s.key != key {
		s.mu.Unlock()
		return nil
	}
	if !s.rejectedCandidate && existingValid {
		s.mu.Unlock()
		return nil
	}
	var quarantineName string
	if _, err := s.base.Lstat(key); err == nil {
		// Quarantine a corrupt group in the same volume, outside candidate names.
		quarantine, err := os.MkdirTemp(s.base.Name(), ".incoming-corrupt-")
		if err != nil {
			s.mu.Unlock()
			return err
		}
		quarantineName = filepath.Base(quarantine)
		if err := s.base.Remove(quarantineName); err != nil {
			s.mu.Unlock()
			return err
		}
		if err := s.base.Rename(key, quarantineName); err != nil {
			s.mu.Unlock()
			return err
		}
		if err := s.base.Rename(staged, key); err != nil {
			restoreErr := s.base.Rename(quarantineName, key)
			s.mu.Unlock()
			return errors.Join(fmt.Errorf("GG_GENERATED_UPLOAD: publish complete group: %w", err), restoreErr)
		}
		s.staged = ""
		s.mu.Unlock()
		_ = os.RemoveAll(filepath.Join(basePath, quarantineName))
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		s.mu.Unlock()
		return err
	}
	if err := s.base.Rename(staged, key); err != nil {
		s.mu.Unlock()
		return fmt.Errorf("GG_GENERATED_UPLOAD: publish complete group: %w", err)
	}
	s.staged = ""
	s.mu.Unlock()
	return nil
}

func rememberManualGroup(cache string, files map[string]fileStamp) error {
	if !matchesManualFiles(filepath.Join(cache, "source-inputs"), files) {
		return nil
	}
	return writeAtomic(filepath.Join(cache, ".verified-manual-r44.json"), func(dst io.Writer) error {
		return json.NewEncoder(dst).Encode(files)
	})
}

func verifiedManualGroup(dir string) bool {
	var files map[string]fileStamp
	return readSmallJSON(filepath.Join(filepath.Dir(dir), ".verified-manual-r44.json"), &files) == nil &&
		matchesManualFiles(dir, files)
}

func matchesManualFiles(dir string, files map[string]fileStamp) bool {
	if len(files) != len(generatedPins) {
		return false
	}
	for _, input := range sourceInputs[:len(sourceInputs)-1] {
		info, err := os.Lstat(filepath.Join(dir, input.Filename))
		if err != nil || !isRegularReleaseAsset(info) || stamp(info) != files[input.Filename] {
			return false
		}
	}
	return true
}
