package goldengate

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math"
	"os"
	"unicode/utf16"
)

// WrapMBRFATAsGPTESP copies the first MBR FAT16 or FAT32 partition into a new GPT disk.
// It returns false without creating a destination when the source layout is unsupported.
func WrapMBRFATAsGPTESP(srcRawPath, dstGPTPath string) (wrapped bool, err error) {
	src, err := os.Open(srcRawPath)
	if err != nil {
		return false, err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return false, err
	}
	if info.Size() < fatSectorSize {
		return false, nil
	}
	var mbr [fatSectorSize]byte
	if _, err := src.ReadAt(mbr[:], 0); err != nil {
		return false, err
	}
	entry := mbr[446:462]
	startLBA := int64(binary.LittleEndian.Uint32(entry[8:]))
	sectors := int64(binary.LittleEndian.Uint32(entry[12:]))
	if !bootSignature(mbr[:]) || entry[4] == 0 || entry[4] == 0xee || startLBA == 0 || sectors == 0 ||
		(startLBA+sectors)*fatSectorSize > info.Size() {
		return false, nil
	}
	sourceOffset, partitionBytes := startLBA*fatSectorSize, sectors*fatSectorSize
	if readFATVolume(src, sourceOffset, partitionBytes) == nil {
		return false, nil
	}

	const (
		espStartLBA    = 2048
		entryCount     = 128
		entrySize      = 128
		arraySectors   = entryCount * entrySize / fatSectorSize
		firstUsableLBA = 2 + arraySectors
	)
	totalSectors := espStartLBA + uint64(sectors) + arraySectors + 1
	backupHeaderLBA := totalSectors - 1
	backupArrayLBA := backupHeaderLBA - arraySectors

	var protectiveMBR [fatSectorSize]byte
	copy(protectiveMBR[446:], []byte{0, 0, 2, 0, 0xee, 0xff, 0xff, 0xff})
	binary.LittleEndian.PutUint32(protectiveMBR[454:], 1)
	binary.LittleEndian.PutUint32(protectiveMBR[458:], uint32(min(backupHeaderLBA, math.MaxUint32)))
	copy(protectiveMBR[510:], "\x55\xaa")

	var entries [entryCount * entrySize]byte
	copy(entries[:], efiPartitionGUID[:])
	partitionGUID := newGPTGUID()
	copy(entries[16:], partitionGUID[:])
	binary.LittleEndian.PutUint64(entries[32:], espStartLBA)
	binary.LittleEndian.PutUint64(entries[40:], backupArrayLBA-1)
	for i, unit := range utf16.Encode([]rune("EFI System Partition")) {
		binary.LittleEndian.PutUint16(entries[56+i*2:], unit)
	}

	const headerSize = 92
	var header [fatSectorSize]byte
	copy(header[:], "EFI PART")
	binary.LittleEndian.PutUint32(header[8:], 0x00010000)
	binary.LittleEndian.PutUint32(header[12:], headerSize)
	binary.LittleEndian.PutUint64(header[40:], firstUsableLBA)
	binary.LittleEndian.PutUint64(header[48:], backupArrayLBA-1)
	diskGUID := newGPTGUID()
	copy(header[56:], diskGUID[:])
	binary.LittleEndian.PutUint32(header[80:], entryCount)
	binary.LittleEndian.PutUint32(header[84:], entrySize)
	binary.LittleEndian.PutUint32(header[88:], crc32.ChecksumIEEE(entries[:]))

	dst, err := os.OpenFile(dstGPTPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false, err
	}
	defer func() {
		err = errors.Join(err, dst.Close())
		if err != nil {
			wrapped = false
			err = errors.Join(err, os.Remove(dstGPTPath))
		}
	}()
	if _, err := dst.WriteAt(protectiveMBR[:], 0); err != nil {
		return false, err
	}
	for _, layout := range [...]struct{ headerLBA, alternateLBA, arrayLBA uint64 }{
		{1, backupHeaderLBA, 2},
		{backupHeaderLBA, 1, backupArrayLBA},
	} {
		binary.LittleEndian.PutUint64(header[24:], layout.headerLBA)
		binary.LittleEndian.PutUint64(header[32:], layout.alternateLBA)
		binary.LittleEndian.PutUint64(header[72:], layout.arrayLBA)
		clear(header[16:20])
		binary.LittleEndian.PutUint32(header[16:], crc32.ChecksumIEEE(header[:headerSize]))
		if _, err := dst.WriteAt(header[:], int64(layout.headerLBA)*fatSectorSize); err != nil {
			return false, err
		}
		if _, err := dst.WriteAt(entries[:], int64(layout.arrayLBA)*fatSectorSize); err != nil {
			return false, err
		}
	}
	const espOffset = espStartLBA * fatSectorSize
	if _, err := dst.Seek(espOffset, io.SeekStart); err != nil {
		return false, err
	}
	if _, err := io.CopyN(dst, io.NewSectionReader(src, sourceOffset, partitionBytes), partitionBytes); err != nil {
		return false, err
	}
	var hiddenSectors [4]byte
	binary.LittleEndian.PutUint32(hiddenSectors[:], espStartLBA)
	if _, err := dst.WriteAt(hiddenSectors[:], espOffset+28); err != nil {
		return false, err
	}
	return true, nil
}

func newGPTGUID() [16]byte {
	var guid [16]byte
	rand.Read(guid[:])
	// GPT stores the UUID version nibble in byte 7 because Data3 is little-endian.
	guid[7] = guid[7]&0x0f | 0x40
	guid[8] = guid[8]&0x3f | 0x80
	return guid
}
