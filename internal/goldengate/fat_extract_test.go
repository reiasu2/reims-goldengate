package goldengate

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

type testFATVolume struct {
	image      []byte
	fat, data  int
	root       int
	entryWidth int
}

func newTestFATVolume(fat32 bool) testFATVolume {
	tableSectors, reserved, rootSectors, clusters, width := 17, 1, 1, 4096, 2
	if fat32 {
		tableSectors, reserved, rootSectors, clusters, width = 512, 32, 0, 65525, 4
	}
	root := (reserved + tableSectors) * fatSectorSize
	data := root + rootSectors*fatSectorSize
	image := make([]byte, data+clusters*fatSectorSize)
	boot := image[:fatSectorSize]
	copy(boot, "\xeb\x3c\x90MSDOS5.0")
	binary.LittleEndian.PutUint16(boot[11:], fatSectorSize)
	boot[13], boot[16], boot[21] = 1, 1, 0xf8
	binary.LittleEndian.PutUint16(boot[14:], uint16(reserved))
	if fat32 {
		binary.LittleEndian.PutUint32(boot[32:], uint32(len(image)/fatSectorSize))
		binary.LittleEndian.PutUint32(boot[36:], uint32(tableSectors))
		binary.LittleEndian.PutUint32(boot[44:], 2)
		copy(boot[82:], "FAT32   ")
	} else {
		binary.LittleEndian.PutUint16(boot[17:], 16)
		binary.LittleEndian.PutUint16(boot[19:], uint16(len(image)/fatSectorSize))
		binary.LittleEndian.PutUint16(boot[22:], uint16(tableSectors))
		copy(boot[54:], "FAT16   ")
	}
	copy(boot[510:], "\x55\xaa")
	v := testFATVolume{image, reserved * fatSectorSize, data, root, width}
	v.link(0, 0x0ffffff8)
	for cluster := 1; cluster <= 13; cluster++ {
		v.link(cluster, 0x0fffffff)
	}
	return v
}

func (v testFATVolume) link(cluster int, next uint32) {
	slot := v.image[v.fat+cluster*v.entryWidth:]
	if v.entryWidth == 4 {
		binary.LittleEndian.PutUint32(slot, next)
	} else {
		binary.LittleEndian.PutUint16(slot, uint16(next))
	}
}

func (v testFATVolume) cluster(n int) []byte {
	return v.image[v.data+(n-2)*fatSectorSize:][:fatSectorSize]
}

func shortFATEntry(alias string, attr byte, cluster uint16, size int) []byte {
	entry := make([]byte, 32)
	copy(entry, alias)
	entry[11] = attr
	binary.LittleEndian.PutUint16(entry[26:], cluster)
	binary.LittleEndian.PutUint32(entry[28:], uint32(size))
	return entry
}

func longFATEntry(name, alias string, attr byte, cluster uint16, size int) []byte {
	var checksum byte
	for _, b := range []byte(alias) {
		checksum = (checksum>>1 | checksum<<7) + b
	}
	units := utf16.Encode([]rune(name))
	if len(units) == 0 || len(units)%13 != 0 {
		units = append(units, 0)
	}
	for len(units)%13 != 0 {
		units = append(units, 0xffff)
	}
	var entries []byte
	for n := len(units) / 13; n > 0; n-- {
		entry := make([]byte, 32)
		entry[0], entry[11], entry[13] = byte(n), 0x0f, checksum
		if n*13 == len(units) {
			entry[0] |= 0x40
		}
		for i, offset := range [13]int{1, 3, 5, 7, 9, 14, 16, 18, 20, 22, 24, 28, 30} {
			binary.LittleEndian.PutUint16(entry[offset:], units[(n-1)*13+i])
		}
		entries = append(entries, entry...)
	}
	return append(entries, shortFATEntry(alias, attr, cluster, size)...)
}

func populatedFAT(fat32 bool) testFATVolume {
	v := newTestFATVolume(fat32)
	copy(v.image[v.root:], longFATEntry("eFi", "EFI        ", 0x10, 3, 0))
	copy(v.cluster(3), shortFATEntry("OC         ", 0x10, 4, 0))
	oc := v.cluster(4)
	n := copy(oc, longFATEntry("config.plist", "CONFIG~1PLI", 0x20, 8, 6))
	n += copy(oc[n:], longFATEntry("Drivers", "DRIVERS    ", 0x10, 5, 0))
	copy(oc[n:], longFATEntry("Kexts", "KEXTS      ", 0x10, 6, 0))
	copy(v.cluster(5), longFATEntry("apfs.efi", "APFS    EFI", 0x20, 9, 4))
	copy(v.cluster(6), longFATEntry("HaoExec.kext", "HAOEXE~1KEX", 0x10, 7, 0))
	copy(v.cluster(7), longFATEntry("Contents", "CONTENTS   ", 0x10, 10, 0))
	items := v.cluster(10)
	n = copy(items, longFATEntry("Info.plist", "INFO~1  PLI", 0x20, 11, 5))
	n += copy(items[n:], longFATEntry("配件-ReimsGraphics.efi", "REIMSG~1EFI", 0x20, 12, 700))
	corrupt := longFATEntry("InvalidName", "FALLBACKEFI", 0x20, 0, 0)
	corrupt[13]++
	copy(items[n:], corrupt)
	copy(v.cluster(8), "config")
	copy(v.cluster(9), "apfs")
	copy(v.cluster(11), "plist")
	copy(v.cluster(12), strings.Repeat("X", 512))
	copy(v.cluster(13), strings.Repeat("X", 188))
	v.link(12, 13)
	return v
}

func partitionTestFAT(layout string, volumes ...testFATVolume) []byte {
	start := 64
	sectors := start + 33
	for _, v := range volumes {
		sectors += len(v.image) / fatSectorSize
	}
	image := make([]byte, sectors*fatSectorSize)
	copy(image[510:], "\x55\xaa")
	table := image[2*fatSectorSize : 34*fatSectorSize]
	for i, v := range volumes {
		count := len(v.image) / fatSectorSize
		copy(image[start*fatSectorSize:], v.image)
		if layout == "GPT" {
			entry := table[i*128:][:128]
			entry[0] = 1
			if i == len(volumes)-1 {
				copy(entry, efiPartitionGUID[:])
			}
			binary.LittleEndian.PutUint64(entry[32:], uint64(start))
			binary.LittleEndian.PutUint64(entry[40:], uint64(start+count-1))
		} else {
			entry := image[446+i*16:][:16]
			entry[4] = 0x06
			if i == len(volumes)-1 {
				entry[4] = 0xef
			}
			binary.LittleEndian.PutUint32(entry[8:], uint32(start))
			binary.LittleEndian.PutUint32(entry[12:], uint32(count))
		}
		start += count
	}
	if layout == "GPT" {
		image[450] = 0xee
		binary.LittleEndian.PutUint32(image[454:], 1)
		binary.LittleEndian.PutUint32(image[458:], uint32(sectors-1))
		header := image[fatSectorSize:][:fatSectorSize]
		copy(header, "EFI PART")
		binary.LittleEndian.PutUint32(header[8:], 0x00010000)
		binary.LittleEndian.PutUint32(header[12:], 92)
		binary.LittleEndian.PutUint64(header[24:], 1)
		binary.LittleEndian.PutUint64(header[32:], uint64(sectors-1))
		binary.LittleEndian.PutUint64(header[40:], 34)
		binary.LittleEndian.PutUint64(header[48:], uint64(sectors-34))
		binary.LittleEndian.PutUint64(header[72:], 2)
		binary.LittleEndian.PutUint32(header[80:], 128)
		binary.LittleEndian.PutUint32(header[84:], 128)
		binary.LittleEndian.PutUint32(header[88:], crc32.ChecksumIEEE(table))
		binary.LittleEndian.PutUint32(header[16:], crc32.ChecksumIEEE(header[:92]))
	}
	return image
}

func extractTestFAT(t *testing.T, image []byte) (string, error) {
	t.Helper()
	dir := t.TempDir()
	raw := filepath.Join(dir, "opencore.img")
	if err := os.WriteFile(raw, image, 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "extracted")
	return dest, ExtractEFIFromRawImage(raw, dest)
}

func TestExtractEFIFromRawImage(t *testing.T) {
	for _, test := range []struct {
		name, layout string
		fat32        bool
		fallback     bool
	}{
		{name: "FAT32 GPT", layout: "GPT", fat32: true},
		{name: "GPT fallback", layout: "GPT", fallback: true},
		{name: "FAT32 MBR", layout: "MBR", fat32: true},
		{name: "FAT16 MBR", layout: "MBR"},
		{name: "FAT16 superfloppy"},
	} {
		t.Run(test.name, func(t *testing.T) {
			volume := populatedFAT(test.fat32)
			image := volume.image
			if test.layout != "" {
				decoy := newTestFATVolume(false)
				if test.fallback {
					clear(decoy.image[:fatSectorSize])
					image = partitionTestFAT(test.layout, volume, decoy)
				} else {
					image = partitionTestFAT(test.layout, decoy, volume)
				}
			}
			dest, err := extractTestFAT(t, image)
			if err != nil {
				t.Fatal(err)
			}
			for path, want := range map[string]string{
				"EFI/OC/config.plist":                                     "config",
				"EFI/OC/Drivers/apfs.efi":                                 "apfs",
				"EFI/OC/Kexts/HaoExec.kext/Contents/Info.plist":           "plist",
				"EFI/OC/Kexts/HaoExec.kext/Contents/配件-ReimsGraphics.efi": strings.Repeat("X", 700),
				"EFI/OC/Kexts/HaoExec.kext/Contents/FALLBACK.EFI":         "",
			} {
				actual, err := os.ReadFile(filepath.Join(dest, path))
				if err != nil || string(actual) != want {
					t.Fatalf("%s: read %d bytes, want %d, error %v", path, len(actual), len(want), err)
				}
				entries, err := os.ReadDir(filepath.Dir(filepath.Join(dest, path)))
				if err != nil {
					t.Fatal(err)
				}
				exact := false
				for _, entry := range entries {
					exact = exact || entry.Name() == filepath.Base(path)
				}
				if !exact {
					t.Errorf("%s: extracted filename lost its casing", path)
				}
			}
		})
	}
}

func TestExtractEFIRejectsMalformedFAT(t *testing.T) {
	for _, test := range []struct {
		name, want string
		change     func(testFATVolume)
	}{
		{name: "file loop", want: "cluster loop", change: func(v testFATVolume) { v.link(13, 12) }},
		{name: "directory loop", want: "cluster loop", change: func(v testFATVolume) { v.link(3, 3) }},
		{name: "directory recursion", want: "cluster loop", change: func(v testFATVolume) {
			copy(v.cluster(5), shortFATEntry("OC         ", 0x10, 4, 0))
		}},
		{name: "file size limit", want: "256 MiB", change: func(v testFATVolume) {
			copy(v.cluster(5), shortFATEntry("BIG     EFI", 0x20, 9, maxEFIBytes+1))
		}},
		{name: "file count limit", want: "4096 files", change: func(v testFATVolume) {
			for n := range maxEFIFiles + 1 {
				cluster := 16 + n/16
				alias := fmt.Sprintf("F%07dEFI", n)
				copy(v.cluster(cluster)[n%16*32:], shortFATEntry(alias, 0x20, 0, 0))
				v.link(cluster, uint32(cluster+1))
			}
			copy(v.cluster(3), shortFATEntry("CROWDED    ", 0x10, 16, 0))
		}},
		{name: "depth limit", want: "depth exceeds", change: func(v testFATVolume) {
			for n := range maxEFIDepth {
				cluster := 32 + n
				copy(v.cluster(cluster), shortFATEntry("DIR        ", 0x10, uint16(cluster+1), 0))
				v.link(cluster, 0xffff)
			}
			copy(v.cluster(3), shortFATEntry("DEEP       ", 0x10, 32, 0))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			volume := populatedFAT(false)
			test.change(volume)
			_, err := extractTestFAT(t, volume.image)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
		})
	}
	for _, path := range []string{"../escape", `..\escape`, "..", "/escape", "file:stream", ""} {
		t.Run(fmt.Sprintf("path %q", path), func(t *testing.T) {
			volume := populatedFAT(false)
			copy(volume.cluster(5), longFATEntry(path, "ESCAPE  EFI", 0x20, 9, 4))
			_, err := extractTestFAT(t, volume.image)
			if err == nil || !strings.Contains(err.Error(), "invalid FAT path component") {
				t.Fatalf("accepted path %q: %v", path, err)
			}
		})
	}
}
