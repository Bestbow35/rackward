//go:build !linux

package widgets

// statfsPath: disks are read on Linux only (Rackward's release binaries).
var statfsPath func(path string) (total, free, avail uint64, err error)
