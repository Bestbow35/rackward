package store

import (
	"os"
	"syscall"
)

// keepOwner gives path the owner of fi (best effort: only root can).
func keepOwner(path string, fi os.FileInfo) {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 {
		_ = os.Chown(path, int(st.Uid), int(st.Gid))
	}
}
