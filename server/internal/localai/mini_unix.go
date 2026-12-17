//go:build unix

package localai

import "syscall"

func sendSignal(pid int, s Signal) error {
	return syscall.Kill(pid, map[Signal]syscall.Signal{SigStop: syscall.SIGSTOP, SigCont: syscall.SIGCONT, SigTerm: syscall.SIGTERM}[s])
}
