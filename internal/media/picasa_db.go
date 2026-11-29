package media

import (
	"database/sql"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func LoadPathMap(db *sql.DB) map[string]string {
	m := make(map[string]string)
	rows, err := db.Query("SELECT path, name FROM media")
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var p, n string
		rows.Scan(&p, &n)
		m[p] = n
	}
	return m
}

// ResolvePicasaPathOptimized uses an in-memory map to speed up resolution
func ResolvePicasaPathOptimized(pathMap map[string]string, winPath string) string {
	p := strings.ReplaceAll(winPath, "\\", "/")
	if strings.Contains(p, ":/") {
		p = "/mnt/" + strings.ToLower(p[0:1]) + p[2:]
	}
	p = filepath.Clean(p)
	if _, ok := pathMap[p]; ok {
		return p
	}
	// Add more discovery logic here if needed (e.g. by filename)
	return p
}

// PMPField represents a single columnar data file
type PMPField struct {
	Name  string
	Type  uint16
	Count uint32
	Data  interface{}
}

// DecodePMP reads a Picasa .pmp file
func DecodePMP(path string) (*PMPField, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	header := make([]byte, 20)
	if _, err := f.Read(header); err != nil {
		return nil, err
	}

	magic := binary.LittleEndian.Uint32(header[0:4])
	if magic != 0x3FCCCCCD {
		return nil, fmt.Errorf("invalid magic number: 0x%X", magic)
	}

	fieldType := binary.LittleEndian.Uint16(header[4:6])
	entryCount := binary.LittleEndian.Uint32(header[16:20])

	field := &PMPField{
		Name:  filepath.Base(path),
		Type:  fieldType,
		Count: entryCount,
	}

	switch fieldType {
	case 0x00, 0x06, 0x07: // Strings
		data := make([]string, entryCount)
		for i := uint32(0); i < entryCount; i++ {
			var s []byte
			b := make([]byte, 1)
			for {
				n, err := f.Read(b)
				if err != nil || n == 0 || b[0] == 0 {
					break
				}
				s = append(s, b[0])
			}
			data[i] = string(s)
		}
		field.Data = data
	case 0x01, 0x07_32: // uint32
		data := make([]uint32, entryCount)
		binary.Read(f, binary.LittleEndian, &data)
		field.Data = data
	case 0x02: // float64
		data := make([]float64, entryCount)
		binary.Read(f, binary.LittleEndian, &data)
		field.Data = data
	case 0x03: // uint8
		data := make([]uint8, entryCount)
		binary.Read(f, binary.LittleEndian, &data)
		field.Data = data
	case 0x04: // uint64
		data := make([]uint64, entryCount)
		binary.Read(f, binary.LittleEndian, &data)
		field.Data = data
	case 0x05: // uint16
		data := make([]uint16, entryCount)
		binary.Read(f, binary.LittleEndian, &data)
		field.Data = data
	}

	return field, nil
}

// ThumbIndexEntry links a PMP row index to a file path
type ThumbIndexEntry struct {
	Path string
}

// DecodeThumbIndex parses the thumbindex.db to get file paths
func DecodeThumbIndex(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}

	if len(data) < 8 {
		return nil, fmt.Errorf("file too small")
	}

	magic := binary.LittleEndian.Uint32(data[0:4])
	if magic != 0x40466666 {
		return nil, fmt.Errorf("invalid thumbindex magic: 0x%X", magic)
	}
	entryCount := binary.LittleEndian.Uint32(data[4:8])

	paths := make([]string, entryCount)
	names := make([]string, entryCount)
	parents := make([]int32, entryCount)

	offset := 8
	for i := uint32(0); i < entryCount; i++ {
		if offset >= len(data) {
			break
		}

		// 1. Read Name
		start := offset
		for offset < len(data) && data[offset] != 0 {
			offset++
		}
		name := string(data[start:offset])
		names[i] = name
		offset++ // skip null

		// 2. The rest of the record is fixed size!
		// Based on hexdump, the parent index is at the END of a 40-byte block following the name
		if offset+40 <= len(data) {
			pIdx := int32(binary.LittleEndian.Uint32(data[offset+36 : offset+40]))
			parents[i] = pIdx
			offset += 40
		}
	}

	// 3. Resolve Full Paths
	for i := uint32(0); i < entryCount; i++ {
		if parents[i] == -1 {
			paths[i] = names[i]
		} else if uint32(parents[i]) < entryCount {
			parentPath := paths[parents[i]]
			paths[i] = filepath.Join(parentPath, names[i])
		} else {
			paths[i] = names[i]
		}
	}

	return paths, nil
}
