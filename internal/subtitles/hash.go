package subtitles

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
)

const hashChunk = 64 * 1024

// MovieHash is the OpenSubtitles file hash: the file size plus the sum of
// the first and last 64 KiB read as little-endian 64-bit words, as 16
// hexadecimal digits. Providers match it against the exact release.
func MovieHash(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // a library file StayArrwhile imported
	if err != nil {
		return "", fmt.Errorf("open for hashing: %w", err)
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	return movieHash(f, st.Size())
}

func movieHash(r io.ReaderAt, size int64) (string, error) {
	if size < hashChunk {
		return "", errors.New("file too small to hash")
	}
	h := uint64(size) //nolint:gosec // size is positive
	buf := make([]byte, hashChunk)
	for _, off := range []int64{0, size - hashChunk} {
		if _, err := r.ReadAt(buf, off); err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("read for hashing: %w", err)
		}
		for i := 0; i < hashChunk; i += 8 {
			h += binary.LittleEndian.Uint64(buf[i:])
		}
	}
	return fmt.Sprintf("%016x", h), nil
}
