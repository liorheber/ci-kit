//go:build !linux && !darwin

package prove

import (
	"crypto/sha256"
	"io"
	"io/fs"
	"os"
)

// Without a portable inode change time, compare contents. A tool may
// preserve file sizes and restore modification times after editing.
type stamp = [sha256.Size]byte

func fileStamp(path string, _ fs.FileInfo) (stamp, error) {
	var sum [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	h.Sum(sum[:0])
	return sum, nil
}
