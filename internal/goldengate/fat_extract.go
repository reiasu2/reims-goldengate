package goldengate

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

const (
	fatSectorSize = 512
	maxEFIBytes   = 256 << 20
	maxEFIFiles   = 4096
	maxEFIDepth   = 32
)

var efiPartitionGUID = [16]byte{0x28, 0x73, 0x2a, 0xc1, 0x1f, 0xf8, 0xd2, 0x11, 0xba, 0x4b, 0x00, 0xa0, 0xc9, 0x3e, 0xc9, 0x3b}

// ExtractEFIFromRawImage copies the EFI directory of a FAT16 or FAT32 disk to destDir.
func ExtractEFIFromRawImage(rawPath, destDir string) error {
	return extractEFIFromRawImage(rawPath, destDir, false)
}

func ExtractDonorEFIFromRawImage(rawPath, destDir string) error {
	return extractEFIFromRawImage(rawPath, destDir, true)
}

func extractEFIFromRawImage(rawPath, destDir string, donor bool) error {
	disk, err := os.Open(rawPath)
	if err != nil {
		return err
	}
	defer disk.Close()
	info, err := disk.Stat()
	if err != nil {
		return err
	}
	fat, err := findFAT(disk, info.Size())
	if err != nil {
		return err
	}
	if donor && !fat.isOnlyPartition() {
		return errors.New("donor OpenCore contains additional or unsupported partitions")
	}
	var efi uint32
	if err := fat.readDir(fat.rootCluster, func(entry fatEntry) error {
		if entry.dir && strings.EqualFold(entry.name, "EFI") {
			if efi != 0 || entry.cluster < 2 {
				return errors.New("invalid or duplicate EFI directory")
			}
			efi = entry.cluster
		} else if donor {
			return fmt.Errorf("donor OpenCore contains unsupported content outside EFI: %s", entry.name)
		}
		return nil
	}); err != nil {
		return err
	}
	if efi == 0 {
		return errors.New("FAT image does not contain an EFI directory")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	dest, err := os.OpenRoot(destDir)
	if err != nil {
		return err
	}
	defer dest.Close()
	return fat.extractDir(dest, "EFI", efi, 1)
}

func (fat *fatVolume) isOnlyPartition() bool {
	if fat.offset == 0 {
		return true
	}
	var sector [fatSectorSize]byte
	if _, err := fat.disk.ReadAt(sector[:], 0); err != nil {
		return false
	}
	var kinds []byte
	for n := range 4 {
		if kind := sector[446+n*16+4]; kind != 0 {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) != 1 {
		return false
	}
	if kinds[0] != 0xee {
		return true
	}
	if _, err := fat.disk.ReadAt(sector[:], fatSectorSize); err != nil {
		return false
	}
	// findGPTFAT has already validated the primary table's bounds.
	table := binary.LittleEndian.Uint64(sector[72:80]) * fatSectorSize
	count := binary.LittleEndian.Uint32(sector[80:84])
	size := uint64(binary.LittleEndian.Uint32(sector[84:88]))
	var found bool
	for i := range count {
		var entry [48]byte
		if _, err := fat.disk.ReadAt(entry[:], int64(table+uint64(i)*size)); err != nil {
			return false
		}
		if [16]byte(entry[:16]) == [16]byte{} {
			continue
		}
		if found || binary.LittleEndian.Uint64(entry[32:40])*fatSectorSize != uint64(fat.offset) {
			return false
		}
		found = true
	}
	return found
}

func findFAT(disk *os.File, size int64) (*fatVolume, error) {
	var mbr [fatSectorSize]byte
	if _, err := disk.ReadAt(mbr[:], 0); err != nil {
		return nil, err
	}
	if bootSignature(mbr[:]) {
		sectors := uint64(size / fatSectorSize)
		var preferred *fatVolume
		priority := 0
		for partition := range 4 {
			entry := mbr[446+partition*16:][:16]
			kind := entry[4]
			rank := 1
			switch kind {
			case 0:
				continue
			case 0xee:
				if fat := findGPTFAT(disk, sectors); fat != nil {
					return fat, nil
				}
				continue
			case 0xef:
				rank = 3
			case 0x0b, 0x0c, 0x0e, 0x06, 0x04, 0x01:
				rank = 2
			}
			start := uint64(binary.LittleEndian.Uint32(entry[8:12]))
			count := uint64(binary.LittleEndian.Uint32(entry[12:16]))
			if rank > priority && start > 0 && start < sectors && count <= sectors-start {
				if fat := readFATVolume(disk, int64(start)*fatSectorSize, int64(count)*fatSectorSize); fat != nil {
					preferred, priority = fat, rank
				}
			}
		}
		if preferred != nil {
			return preferred, nil
		}
		if fat := readFATVolume(disk, 0, size); fat != nil {
			return fat, nil
		}
	}
	return nil, errors.New("no FAT16 or FAT32 volume found in the OpenCore image")
}

func findGPTFAT(disk *os.File, sectors uint64) *fatVolume {
	var header [fatSectorSize]byte
	if _, err := disk.ReadAt(header[:], fatSectorSize); err != nil || string(header[:8]) != "EFI PART" {
		return nil
	}
	headerSize := binary.LittleEndian.Uint32(header[12:16])
	firstUsable := binary.LittleEndian.Uint64(header[40:48])
	lastUsable := binary.LittleEndian.Uint64(header[48:56])
	tableLBA := binary.LittleEndian.Uint64(header[72:80])
	count := uint64(binary.LittleEndian.Uint32(header[80:84]))
	entrySize := uint64(binary.LittleEndian.Uint32(header[84:88]))
	if headerSize < 92 || headerSize > fatSectorSize || binary.LittleEndian.Uint64(header[24:32]) != 1 ||
		firstUsable > lastUsable || lastUsable >= sectors || tableLBA < 2 || tableLBA >= firstUsable ||
		entrySize < 128 || entrySize%128 != 0 || count > (firstUsable-tableLBA)*fatSectorSize/entrySize {
		return nil
	}
	var first *fatVolume
	var entry [48]byte
	for i := range count {
		if _, err := disk.ReadAt(entry[:], int64(tableLBA*fatSectorSize+i*entrySize)); err != nil {
			return nil
		}
		kind := [16]byte(entry[:16])
		isESP := kind == efiPartitionGUID
		if kind == [16]byte{} || first != nil && !isESP {
			continue
		}
		start := binary.LittleEndian.Uint64(entry[32:40])
		end := binary.LittleEndian.Uint64(entry[40:48])
		if start < firstUsable || start > end || end > lastUsable {
			continue
		}
		if fat := readFATVolume(disk, int64(start)*fatSectorSize, int64(end-start+1)*fatSectorSize); fat != nil {
			if isESP {
				return fat
			}
			first = fat
		}
	}
	return first
}

type fatVolume struct {
	disk        *os.File
	offset      int64
	fat, data   int64
	root        int64
	rootSize    int
	rootCluster uint32
	clusterSize int
	lastCluster uint32
	entrySize   int
	visited     map[uint32]struct{}
	dirBytes    int64
	fileBytes   int64
	files       int
}

func bootSignature(sector []byte) bool {
	return sector[510] == 0x55 && sector[511] == 0xaa
}

func readFATVolume(disk *os.File, offset, length int64) *fatVolume {
	var boot [fatSectorSize]byte
	if length < fatSectorSize {
		return nil
	}
	if _, err := disk.ReadAt(boot[:], offset); err != nil || !bootSignature(boot[:]) {
		return nil
	}
	sectorSize := int64(binary.LittleEndian.Uint16(boot[11:13]))
	switch sectorSize {
	case 512, 1024, 2048, 4096:
	default:
		return nil
	}
	sectorsPerCluster := int64(boot[13])
	reserved := int64(binary.LittleEndian.Uint16(boot[14:16]))
	tables := int64(boot[16])
	rootEntries := int64(binary.LittleEndian.Uint16(boot[17:19]))
	sectors := int64(binary.LittleEndian.Uint16(boot[19:21]))
	if sectors == 0 {
		sectors = int64(binary.LittleEndian.Uint32(boot[32:36]))
	}
	if sectors > length/sectorSize || sectorsPerCluster == 0 || sectorsPerCluster > 128 ||
		sectorsPerCluster&(sectorsPerCluster-1) != 0 || reserved == 0 || tables == 0 {
		return nil
	}
	tableSectors := int64(binary.LittleEndian.Uint16(boot[22:24]))
	rootSectors := (rootEntries*32 + sectorSize - 1) / sectorSize
	entrySize, clusterLimit := 2, int64(0xffef)
	var rootCluster uint32
	var activeTable int64
	if tableSectors == 0 {
		if rootEntries != 0 || binary.LittleEndian.Uint16(boot[42:44]) != 0 {
			return nil
		}
		tableSectors = int64(binary.LittleEndian.Uint32(boot[36:40]))
		rootCluster = binary.LittleEndian.Uint32(boot[44:48])
		if rootCluster < 2 {
			return nil
		}
		if flags := boot[40]; flags&0x80 != 0 {
			activeTable = int64(flags & 0x0f)
		}
		entrySize, clusterLimit = 4, 0x0fffffef
	} else if rootEntries == 0 {
		return nil
	}
	rootStart := reserved + tables*tableSectors
	dataStart := rootStart + rootSectors
	clusters := (sectors - dataStart) / sectorsPerCluster
	if tableSectors == 0 || activeTable >= tables || clusters < 1 || clusters+1 > clusterLimit ||
		int64(rootCluster) > clusters+1 || (clusters+2)*int64(entrySize) > tableSectors*sectorSize {
		return nil
	}
	// The fixed-root BPB layout is shared by FAT12 and FAT16.
	if entrySize == 2 && clusters < 4085 && string(boot[54:62]) != "FAT16   " {
		return nil
	}
	return &fatVolume{
		disk: disk, offset: offset, fat: offset + (reserved+activeTable*tableSectors)*sectorSize,
		data: offset + dataStart*sectorSize, root: offset + rootStart*sectorSize, rootSize: int(rootEntries * 32),
		rootCluster: rootCluster, clusterSize: int(sectorsPerCluster * sectorSize), lastCluster: uint32(clusters + 1),
		entrySize: entrySize, visited: make(map[uint32]struct{}),
	}
}

func (fat *fatVolume) walkChain(first uint32, visit func(int64) error) error {
	for cluster := first; ; {
		if cluster < 2 || cluster > fat.lastCluster {
			return fmt.Errorf("invalid FAT cluster %d", cluster)
		}
		if _, visited := fat.visited[cluster]; visited {
			return fmt.Errorf("FAT cluster loop or cross-link at cluster %d", cluster)
		}
		fat.visited[cluster] = struct{}{}
		if err := visit(fat.data + int64(cluster-2)*int64(fat.clusterSize)); err != nil {
			return err
		}
		var raw [4]byte
		if _, err := fat.disk.ReadAt(raw[:fat.entrySize], fat.fat+int64(cluster)*int64(fat.entrySize)); err != nil {
			return err
		}
		next, end := uint32(binary.LittleEndian.Uint16(raw[:2])), uint32(0xfff8)
		if fat.entrySize == 4 {
			next, end = binary.LittleEndian.Uint32(raw[:])&0x0fffffff, 0x0ffffff8
		}
		if next >= end {
			return nil
		}
		cluster = next
	}
}

type fatEntry struct {
	name    string
	dir     bool
	cluster uint32
	size    uint32
}

func (fat *fatVolume) readDir(cluster uint32, visit func(fatEntry) error) error {
	var longName fatLongName
	end := false
	size := fat.clusterSize
	if cluster == 0 && fat.entrySize == 2 {
		size = fat.rootSize
	}
	block := make([]byte, size)
	read := func(offset int64) error {
		fat.dirBytes += int64(size)
		if fat.dirBytes > maxEFIBytes {
			return errors.New("FAT directories exceed 256 MiB")
		}
		if end {
			return nil
		}
		if _, err := fat.disk.ReadAt(block, offset); err != nil {
			return err
		}
		for i := 0; i < len(block); i += 32 {
			raw := block[i : i+32]
			switch raw[0] {
			case 0:
				end = true
				return nil
			case 0xe5:
				longName.next, longName.length = 0, 0
				continue
			}
			attr := raw[11]
			if attr == 0x0f {
				longName.add(raw)
				continue
			}
			name, hasLongName := longName.name(raw)
			longName.next, longName.length = 0, 0
			dir := attr&0x10 != 0
			if attr&0x08 != 0 || dir && !hasLongName &&
				(string(raw[:11]) == ".          " || string(raw[:11]) == "..         ") {
				continue
			}
			if !hasLongName {
				name = fatShortName(raw)
			}
			if name == "." || name == ".." || strings.ContainsAny(name, "/\\:\x00") ||
				strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || !filepath.IsLocal(name) {
				return fmt.Errorf("invalid FAT path component %q", name)
			}
			first := uint32(binary.LittleEndian.Uint16(raw[26:28]))
			if fat.entrySize == 4 {
				first |= uint32(binary.LittleEndian.Uint16(raw[20:22])&0x0fff) << 16
			}
			if err := visit(fatEntry{name, dir, first, binary.LittleEndian.Uint32(raw[28:32])}); err != nil {
				return err
			}
		}
		return nil
	}
	if cluster == 0 && fat.entrySize == 2 {
		return read(fat.root)
	}
	return fat.walkChain(cluster, read)
}

func (fat *fatVolume) extractDir(dest *os.Root, path string, cluster uint32, depth int) error {
	if depth > maxEFIDepth {
		return errors.New("EFI directory depth exceeds 32")
	}
	if err := dest.Mkdir(path, 0o755); err != nil {
		return err
	}
	return fat.readDir(cluster, func(entry fatEntry) error {
		target := filepath.Join(path, entry.name)
		if entry.dir {
			if entry.cluster < 2 {
				return fmt.Errorf("invalid FAT directory start cluster for %s", target)
			}
			return fat.extractDir(dest, target, entry.cluster, depth+1)
		}
		fat.files++
		fat.fileBytes += int64(entry.size)
		if fat.files > maxEFIFiles || fat.fileBytes > maxEFIBytes {
			return errors.New("extracted EFI exceeds 4096 files or 256 MiB")
		}
		return fat.extractFile(dest, target, entry)
	})
}

func (fat *fatVolume) extractFile(dest *os.Root, path string, entry fatEntry) error {
	out, err := dest.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if entry.cluster == 0 && entry.size == 0 {
		return out.Close()
	}
	remaining := int64(entry.size)
	block := make([]byte, min(int64(fat.clusterSize), remaining))
	err = fat.walkChain(entry.cluster, func(offset int64) error {
		if remaining == 0 {
			return fmt.Errorf("FAT cluster chain exceeds file size for %s", path)
		}
		data := block[:min(int64(len(block)), remaining)]
		if _, err := fat.disk.ReadAt(data, offset); err != nil {
			return err
		}
		if _, err := out.Write(data); err != nil {
			return err
		}
		remaining -= int64(len(data))
		return nil
	})
	if err == nil && remaining != 0 {
		err = fmt.Errorf("FAT cluster chain is shorter than %s", path)
	}
	return errors.Join(err, out.Close())
}

type fatLongName struct {
	units        [260]uint16
	length, next int
	checksum     byte
}

func (lfn *fatLongName) add(raw []byte) {
	ordinal := int(raw[0] & 0x1f)
	if raw[0]&0xa0 != 0 || ordinal < 1 || ordinal > 20 || raw[12] != 0 || raw[26] != 0 || raw[27] != 0 {
		lfn.next, lfn.length = 0, 0
		return
	}
	if raw[0]&0x40 != 0 {
		lfn.length, lfn.next, lfn.checksum = ordinal*13, ordinal, raw[13]
	}
	if lfn.next != ordinal || lfn.checksum != raw[13] {
		lfn.next, lfn.length = 0, 0
		return
	}
	for i, offset := range [...]int{1, 3, 5, 7, 9, 14, 16, 18, 20, 22, 24, 28, 30} {
		lfn.units[(ordinal-1)*13+i] = binary.LittleEndian.Uint16(raw[offset : offset+2])
	}
	lfn.next--
}

func (lfn *fatLongName) name(short []byte) (string, bool) {
	if lfn.length == 0 || lfn.next != 0 {
		return "", false
	}
	var checksum byte
	for _, char := range short[:11] {
		checksum = checksum>>1 | checksum<<7
		checksum += char
	}
	if checksum != lfn.checksum {
		return "", false
	}
	length := lfn.length
	for i, unit := range lfn.units[:lfn.length] {
		switch {
		case unit == 0 && length == lfn.length:
			length = i
		case unit == 0xffff && i > length:
		case unit == 0xffff || i > length:
			return "", false
		}
	}
	if length > 255 || length != 0 && length <= lfn.length-13 {
		return "", false
	}
	return string(utf16.Decode(lfn.units[:length])), true
}

func fatShortName(raw []byte) string {
	base := strings.TrimRight(string(raw[:8]), " ")
	if raw[0] == 0x05 {
		base = "\xe5" + base[1:]
	}
	ext := strings.TrimRight(string(raw[8:11]), " ")
	if raw[12]&0x08 != 0 {
		base = strings.ToLower(base)
	}
	if raw[12]&0x10 != 0 {
		ext = strings.ToLower(ext)
	}
	if ext == "" {
		return base
	}
	return base + "." + ext
}
