package store

import (
	"os"
	"syscall"
)

// keepOwner gives f the owner of fi (best effort: only root can).
func keepOwner(f *os.File, fi os.FileInfo) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 {
		_ = f.Chown(int(st.Uid), int(st.Gid))
	}
}
