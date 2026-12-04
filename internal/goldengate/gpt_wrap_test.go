package goldengate

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWrapMBRFATAsGPTESP(t *testing.T) {
	for _, test := range []struct {
		name  string
		fat32 bool
	}{{"FAT16", false}, {"FAT32", true}} {
		t.Run(test.name, func(t *testing.T) {
			volume := populatedFAT(test.fat32)
			binary.LittleEndian.PutUint32(volume.image[28:], 64)
			dir := t.TempDir()
			src := filepath.Join(dir, "mbr.img")
			dst := filepath.Join(dir, "gpt.img")
			if err := os.WriteFile(src, partitionTestFAT("MBR", volume), 0o600); err != nil {
				t.Fatal(err)
			}
			if wrapped, err := WrapMBRFATAsGPTESP(src, dst); !wrapped || err != nil {
				t.Fatalf("wrap = %t, %v", wrapped, err)
			}
			image, err := os.ReadFile(dst)
			if err != nil {
				t.Fatal(err)
			}
			const espStart = 2048
			espEnd := espStart + uint64(len(volume.image)/512) - 1
			lastLBA := espEnd + 33
			if uint64(len(image)) != (lastLBA+1)*512 {
				t.Fatalf("GPT image size = %d bytes, want %d", len(image), (lastLBA+1)*512)
			}
			if !bytes.Equal(image[446:454], []byte{0, 0, 2, 0, 0xee, 0xff, 0xff, 0xff}) ||
				binary.LittleEndian.Uint32(image[454:]) != 1 || binary.LittleEndian.Uint32(image[458:]) != uint32(lastLBA) ||
				!bytes.Equal(image[462:510], make([]byte, 48)) || string(image[510:512]) != "\x55\xaa" {
				t.Fatalf("invalid protective MBR: %x", image[446:512])
			}
			primaryGUID, primaryArray := checkWrappedGPTHeader(t, image, 1, lastLBA, 2, espEnd)
			backupGUID, backupArray := checkWrappedGPTHeader(t, image, lastLBA, 1, lastLBA-32, espEnd)
			if primaryGUID != backupGUID || !bytes.Equal(primaryArray, backupArray) {
				t.Fatal("primary and backup GPT disagree")
			}
			if hex.EncodeToString(primaryArray[:16]) != "28732ac11ff8d211ba4b00a0c93ec93b" ||
				binary.LittleEndian.Uint64(primaryArray[32:]) != espStart ||
				binary.LittleEndian.Uint64(primaryArray[40:]) != espEnd ||
				binary.LittleEndian.Uint64(primaryArray[48:]) != 0 ||
				!bytes.Equal(primaryArray[128:], make([]byte, len(primaryArray)-128)) {
				t.Fatalf("invalid GPT partition entry: %x", primaryArray[:128])
			}
			partitionGUID := [16]byte(primaryArray[16:32])
			if partitionGUID[7]>>4 != 4 || partitionGUID[8]>>6 != 2 || partitionGUID == primaryGUID {
				t.Fatalf("invalid GPT partition GUID: %x", partitionGUID)
			}
			var name [36]uint16
			for i := range name {
				name[i] = binary.LittleEndian.Uint16(primaryArray[56+i*2:])
			}
			if got := strings.TrimRight(string(utf16.Decode(name[:])), "\x00"); got != "EFI System Partition" {
				t.Fatalf("GPT partition name = %q", got)
			}
			partition := image[espStart*512 : (espEnd+1)*512]
			if got := binary.LittleEndian.Uint32(partition[28:]); got != espStart {
				t.Fatalf("BPB HiddenSectors = %d, want %d", got, espStart)
			}
			if !bytes.Equal(partition[:28], volume.image[:28]) || !bytes.Equal(partition[32:], volume.image[32:]) {
				t.Fatal("the FAT partition changed outside BPB HiddenSectors")
			}

			outDir := filepath.Join(dir, "extracted")
			if err := ExtractEFIFromRawImage(dst, outDir); err != nil {
				t.Fatal(err)
			}
			want := map[string]string{
				"EFI/OC/config.plist":                                     "config",
				"EFI/OC/Drivers/apfs.efi":                                 "apfs",
				"EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist":           "plist",
				"EFI/OC/Kexts/HaoExec.kext/Contents/配件-ReimsGraphics.efi": strings.Repeat("X", 700),
				"EFI/OC/Kexts/HaoExec.kext/Contents/FALLBACK.EFI":         "",
			}
			got := make(map[string]string)
			if err := fs.WalkDir(os.DirFS(outDir), ".", func(path string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				data, err := os.ReadFile(filepath.Join(outDir, path))
				got[path] = string(data)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(got, want) {
				t.Fatalf("extracted files differ: %q", got)
			}
		})
	}
}

func checkWrappedGPTHeader(t *testing.T, image []byte, lba, alternate, entriesLBA, espEnd uint64) ([16]byte, []byte) {
	t.Helper()
	header := image[lba*512:][:512]
	if string(header[:8]) != "EFI PART" || binary.LittleEndian.Uint32(header[8:]) != 0x00010000 ||
		binary.LittleEndian.Uint32(header[12:]) != 92 || binary.LittleEndian.Uint32(header[20:]) != 0 ||
		binary.LittleEndian.Uint64(header[24:]) != lba || binary.LittleEndian.Uint64(header[32:]) != alternate ||
		binary.LittleEndian.Uint64(header[40:]) != 34 || binary.LittleEndian.Uint64(header[48:]) != espEnd ||
		binary.LittleEndian.Uint64(header[72:]) != entriesLBA || binary.LittleEndian.Uint32(header[80:]) != 128 ||
		binary.LittleEndian.Uint32(header[84:]) != 128 {
		t.Fatalf("invalid GPT header at LBA %d: %x", lba, header[:92])
	}
	checksum := binary.LittleEndian.Uint32(header[16:])
	crcInput := [92]byte(header[:92])
	clear(crcInput[16:20])
	if crc32.ChecksumIEEE(crcInput[:]) != checksum {
		t.Fatalf("invalid GPT header CRC at LBA %d", lba)
	}
	entries := image[entriesLBA*512:][:128*128]
	if crc32.ChecksumIEEE(entries) != binary.LittleEndian.Uint32(header[88:]) {
		t.Fatalf("invalid GPT partition array CRC at LBA %d", entriesLBA)
	}
	diskGUID := [16]byte(header[56:72])
	if diskGUID[7]>>4 != 4 || diskGUID[8]>>6 != 2 {
		t.Fatalf("invalid GPT disk GUID: %x", diskGUID)
	}
	return diskGUID, entries
}

func TestWrapMBRFATAsGPTESPUnsupported(t *testing.T) {
	for _, test := range []struct {
		name   string
		layout string
		alter  func([]byte)
	}{
		{name: "tiny fake image"},
		{name: "missing MBR signature", layout: "MBR", alter: func(image []byte) { image[510] = 0 }},
		{name: "protective MBR", layout: "GPT"},
		{name: "partition beyond disk", layout: "MBR", alter: func(image []byte) {
			binary.LittleEndian.PutUint32(image[458:], ^uint32(0))
		}},
		{name: "invalid FAT BPB", layout: "MBR", alter: func(image []byte) {
			image[64*512+13] = 3
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			image := []byte("fake raw image")
			if test.layout != "" {
				image = partitionTestFAT(test.layout, newTestFATVolume(false))
			}
			if test.alter != nil {
				test.alter(image)
			}
			dir := t.TempDir()
			src, dst := filepath.Join(dir, "source.img"), filepath.Join(dir, "gpt.img")
			if err := os.WriteFile(src, image, 0o600); err != nil {
				t.Fatal(err)
			}
			if wrapped, err := WrapMBRFATAsGPTESP(src, dst); wrapped || err != nil {
				t.Fatalf("wrap = %t, %v, want false, nil", wrapped, err)
			}
			if _, err := os.Stat(dst); !os.IsNotExist(err) {
				t.Fatalf("destination should not exist: %v", err)
			}
		})
	}
}
