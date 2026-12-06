//go:build !unix

package sysinfo

import "errors"

// Disk is only implemented on unix; the server targets Linux, this keeps Windows builds compiling.
func Disk(string) (uint64, uint64, error) { return 0, 0, errors.New("unsupported") }
