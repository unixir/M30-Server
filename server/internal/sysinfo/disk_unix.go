//go:build unix

package sysinfo

import "syscall"

// Disk returns total and available bytes of the filesystem holding path.
func Disk(path string) (total, free uint64, err error) {
	var st syscall.Statfs_t
	if err = syscall.Statfs(path, &st); err != nil {
		return
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize), nil
}
