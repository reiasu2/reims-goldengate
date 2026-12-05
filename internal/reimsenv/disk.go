package reimsenv

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func inspectDisk(ctx context.Context, r Runtime, path string, openCore bool) (string, error) {
	info, err := inspectDiskMetadata(ctx, r, path, openCore)
	return info.Format, err
}

type diskMetadata struct {
	Format  string
	Size    uint64 `json:"virtual-size"`
	Backing string `json:"backing-filename"`
}

func inspectDiskMetadata(ctx context.Context, r Runtime, path string, openCore bool) (diskMetadata, error) {
	format, err := diskFormat(path, openCore)
	if err != nil {
		return diskMetadata{}, err
	}
	raw, err := r.Tool(ctx, "", r.QemuImg, "info", "--output=json", "-f", format, path)
	if err != nil {
		return diskMetadata{}, err
	}
	var info diskMetadata
	if err := json.Unmarshal(raw, &info); err != nil {
		return diskMetadata{}, err
	}
	if info.Format != format || info.Size == 0 || info.Backing != "" {
		return diskMetadata{}, errors.New("the source must be an independent disk image")
	}
	return info, nil
}
func diskFormat(path string, openCore bool) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	var header [80]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return "", err
	}
	switch string(header[:4]) {
	case "QFI\xfb":
		version := binary.BigEndian.Uint32(header[4:8])
		if version != 2 && version != 3 {
			return "", errors.New("unsupported QCOW2 version")
		}
		backing := binary.BigEndian.Uint64(header[8:16]) != 0 || binary.BigEndian.Uint32(header[16:20]) != 0
		if backing || version == 3 && binary.BigEndian.Uint64(header[72:80])&4 != 0 {
			return "", errors.New("QCOW2 images with a backing disk or external data file cannot be imported")
		}
		return "qcow2", nil
	case "KDMV":
		if openCore {
			return "", errors.New("OpenCore requires a QCOW2 or raw image")
		}
		if err := standaloneVMDK(file, header[:]); err != nil {
			return "", err
		}
		return "vmdk", nil
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".img", ".raw":
		return "raw", nil
	default:
		return "", errors.New("expected a QCOW2, IMG, RAW or standalone VMDK image")
	}
}

var vmdkExtent = regexp.MustCompile(`^RW[ \t]+[0-9]+[ \t]+SPARSE[ \t]+"([^"]+)"[ \t]*$`)

func standaloneVMDK(file *os.File, hdr []byte) error {
	offset := binary.LittleEndian.Uint64(hdr[28:36])
	sectors := binary.LittleEndian.Uint64(hdr[36:44])
	if offset == 0 || offset > (1<<63-1)>>9 || sectors == 0 || sectors > 128 {
		return errors.New("VMDK requires one embedded disk descriptor")
	}
	raw := make([]byte, sectors*512)
	if _, err := file.ReadAt(raw, int64(offset*512)); err != nil {
		return err
	}
	text, _, _ := strings.Cut(string(raw), "\x00")
	count := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "parentFileNameHint") || strings.HasPrefix(line, "ZERO ") {
			return errors.New("VMDK references a backing image or additional extent")
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || fields[0] != "RW" && fields[0] != "RDONLY" && fields[0] != "NOACCESS" {
			continue
		}
		match := vmdkExtent.FindStringSubmatch(line)
		if len(match) != 2 || !sameDonorPath(match[1], filepath.Base(file.Name())) {
			return fmt.Errorf("VMDK extent is not contained in the selected file")
		}
		count++
	}
	if count != 1 {
		return errors.New("VMDK requires one embedded extent")
	}
	return nil
}
