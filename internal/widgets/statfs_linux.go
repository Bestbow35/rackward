package widgets

import "syscall"

// statfsPath is a file system's size, free and available bytes.
func statfsPath(path string) (total, free, avail uint64, err error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return 0, 0, 0, err
	}
	bs := uint64(s.Bsize) //nolint:gosec // a block size is positive
	return s.Blocks * bs, s.Bfree * bs, s.Bavail * bs, nil
}
