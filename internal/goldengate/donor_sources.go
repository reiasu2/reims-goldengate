package goldengate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const oclpCommit = "e2107e05d9ce574e9ac3fd8b223e20a2edb7ba53"
const codeidRuntimeCommit = "33a0a0404d3f5c3008c79e295026ea99bee563eb"
const donorSourceRef = "refs/heads/goldengate"

var interruptedGitFetch = regexp.MustCompile(`(?i)\bcurl (18|28|52|55|56|92)\b|\bconnection reset by peer\b|\bfatal: early EOF\b`)

var donorSources = [...]struct{ ID, Repo, Commit string }{
	{"donor-oclp-source", "dortania/OpenCore-Legacy-Patcher", oclpCommit},
	{"donor-codeid-source", "lythka/hao-runtime", codeidRuntimeCommit},
}

type DonorAsset struct {
	name string
	info os.FileInfo
	sha  string
}

func (a DonorAsset) open(root *os.Root) (*os.File, error) {
	file, err := openLocalReleaseAsset(root, a.name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && (!os.SameFile(a.info, info) || stamp(a.info) != stamp(info)) {
		err = errors.New("donor cache asset changed after verification")
	}
	if err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return file, nil
}

func inspectDonorAsset(ctx context.Context, root *os.Root, name string) (DonorAsset, error) {
	file, err := openLocalReleaseAsset(root, name)
	if err != nil {
		return DonorAsset{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return DonorAsset{}, err
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, downloadReader{ctx, file}); err != nil {
		return DonorAsset{}, err
	}
	asset := DonorAsset{name, info, hex.EncodeToString(digest.Sum(nil))}
	verified, err := asset.open(root)
	if err != nil {
		return DonorAsset{}, err
	}
	return asset, verified.Close()
}

func runDonorGit(ctx context.Context, git, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, git, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func removeDonorGitDir(dir string) {
	// Git marks its packs and loose objects read-only, which blocks deletion on Windows.
	if runtime.GOOS == "windows" {
		_ = filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if err == nil && entry.Type().IsRegular() {
				_ = os.Chmod(path, 0o600)
			}
			return nil
		})
	}
	_ = os.RemoveAll(dir)
}

func checkDonorBundle(ctx context.Context, git, work, path, commit string) error {
	verify, err := os.MkdirTemp(work, "verify-")
	if err != nil {
		return err
	}
	defer removeDonorGitDir(verify)
	if _, err := runDonorGit(ctx, git, verify, "init", "--bare", "--quiet"); err != nil {
		return err
	}
	heads, err := runDonorGit(ctx, git, verify, "bundle", "list-heads", path)
	if err != nil {
		return err
	}
	if heads != commit+" "+donorSourceRef {
		return errors.New("unexpected pinned source bundle ref")
	}
	if _, err := runDonorGit(ctx, git, verify, "bundle", "verify", path); err != nil {
		return err
	}
	// Bundle verification checks prerequisites but misses absent parents in a shallow pack.
	_, err = runDonorGit(ctx, git, verify, "clone", "--quiet", "--no-checkout", "--branch", "goldengate", path, "checkout")
	return err
}

func prepareDonorBundles(ctx context.Context, root *os.Root, assets map[string]DonorAsset, progress func(ProgressEvent)) error {
	git, err := exec.LookPath("git")
	if err != nil {
		return errors.New("GG_TOOL_SOURCE: Git is required on the host to prepare pinned donor source bundles")
	}
	work, err := os.MkdirTemp(root.Name(), ".donor-bundles-")
	if err != nil {
		return err
	}
	defer removeDonorGitDir(work)
	for _, source := range donorSources {
		name := source.ID + "-" + source.Commit + ".bundle"
		path := filepath.Join(root.Name(), name)
		asset, err := inspectDonorAsset(ctx, root, name)
		if err == nil {
			err = checkDonorBundle(ctx, git, work, path, source.Commit)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			progress(ProgressEvent{StepDownload, 0, "Preparing pinned Git source for " + source.Repo})
			repo := filepath.Join(work, source.ID)
			if _, err := runDonorGit(ctx, git, work, "init", "--bare", "--quiet", repo); err != nil {
				return err
			}
			fetch := []string{"fetch", "--no-tags", "https://github.com/" + source.Repo + ".git", source.Commit + ":" + donorSourceRef}
			_, err = runDonorGit(ctx, git, repo, fetch...)
			if err != nil && ctx.Err() == nil && interruptedGitFetch.MatchString(err.Error()) {
				progress(ProgressEvent{StepDownload, 0, "Git transfer interrupted, retrying " + source.Repo + " over HTTP/1.1"})
				_, err = runDonorGit(ctx, git, repo, append([]string{"-c", "http.version=HTTP/1.1"}, fetch...)...)
			}
			if err != nil {
				return fmt.Errorf("GG_TOOL_SOURCE: %s: %w", source.Repo, err)
			}
			staged := filepath.Join(work, name)
			if _, err := runDonorGit(ctx, git, repo, "bundle", "create", staged, donorSourceRef); err != nil {
				return err
			}
			if err := checkDonorBundle(ctx, git, work, staged, source.Commit); err != nil {
				return err
			}
			if err := os.Rename(staged, path); err != nil {
				return err
			}
			asset, err = inspectDonorAsset(ctx, root, name)
			if err != nil {
				return err
			}
		}
		assets[source.ID] = asset
	}
	return nil
}
