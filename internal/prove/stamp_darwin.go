package prove

import (
	"io/fs"
	"syscall"
)

type stamp = syscall.Timespec

func fileStamp(_ string, f fs.FileInfo) (stamp, error) {
	return f.Sys().(*syscall.Stat_t).Ctimespec, nil
}
