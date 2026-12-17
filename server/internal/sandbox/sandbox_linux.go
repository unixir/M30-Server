//go:build linux

package sandbox

import (
	"errors"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
)

// User runs the code: created by m30-start with uid 2950 (Android's OEM-reserved range, so no app gets it). It is in
// no Android network group, so the kernel (ANDROID_PARANOID_NETWORK) denies it sockets, internet and localhost alike,
// and it can't read /srv (m30-start makes that root-only) or Tailscale's socket.
const User = "coderun"

const inetGroup = 3003 // Android's AID_INET: may open internet sockets

func lookup() (uid, gid int, err error) {
	u, err := user.Lookup(User)
	if err != nil {
		return 0, 0, errors.New("the sandbox user " + User + " is missing, so code isn't run (m30-start creates it)")
	}
	uid, _ = strconv.Atoi(u.Uid)
	gid, _ = strconv.Atoi(u.Gid)
	if uid == 0 {
		return 0, 0, errors.New("the sandbox user must not be root")
	}
	return uid, gid, nil
}

// Own makes dir (and its parents) and gives it to the sandbox user, so code run there can write in it.
func Own(dir string) error {
	uid, gid, err := lookup()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.Chown(dir, uid, gid)
}

// confine makes cmd run as User in its own process group under limits (processes, file size, open files, CPU
// seconds). done kills anything left running as User.
func confine(cmd *exec.Cmd, home string, o Opts) (func(), error) {
	uid, gid, err := lookup()
	if err != nil {
		return nil, err
	}
	if err := os.Chown(home, uid, gid); err != nil {
		return nil, err
	}
	prlimit, err := exec.LookPath("prlimit")
	if err != nil {
		return nil, err
	}
	cmd.Args = append([]string{"prlimit", "--nproc=" + strconv.Itoa(max(o.Procs, 128)), "--fsize=104857600", "--nofile=1024",
		"--cpu=" + strconv.Itoa(int(o.Timeout.Seconds())+10), "--",
		// first in line for the kernel's out-of-memory killer, before the server or Android's apps
		"/bin/sh", "-c", `echo 1000 > /proc/self/oom_score_adj; exec "$0" "$@"`, cmd.Path}, cmd.Args[1:]...)
	cmd.Path = prlimit
	groups := []uint32{}
	if o.Net {
		groups = append(groups, inetGroup)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: groups}, Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }  // the whole group
	return func() { _ = exec.Command("pkill", "-9", "-u", strconv.Itoa(uid)).Run() }, nil // and anything that left it
}
