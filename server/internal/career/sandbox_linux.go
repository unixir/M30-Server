//go:build linux

package career

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"syscall"
)

// SandboxUser runs code: created by setup-debian.sh with uid 2950 (Android's OEM-reserved range, so no app gets
// it). It is in no Android network group, so the kernel denies it internet sockets, and it can't read /srv (m30-start
// makes that root-only) or Tailscale's socket.
const SandboxUser = "coderun"

// sandboxed builds a command that runs as SandboxUser in its own process group, under limits (processes, file size,
// open files, CPU seconds), with a fresh home folder. done kills anything it left running and removes the folder.
func sandboxed(ctx context.Context, name string, args ...string) (*exec.Cmd, func(), error) {
	u, err := user.Lookup(SandboxUser)
	if err != nil {
		return nil, nil, errors.New("the sandbox user " + SandboxUser + " is missing, so code isn't run (see setup-debian.sh)")
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	if uid == 0 {
		return nil, nil, errors.New("the sandbox user must not be root")
	}
	home, err := os.MkdirTemp("", "coderun-")
	if err != nil {
		return nil, nil, err
	}
	if err := os.Chown(home, uid, gid); err != nil {
		os.RemoveAll(home)
		return nil, nil, err
	}
	cmd := exec.CommandContext(ctx, "prlimit", append([]string{"--nproc=128", "--fsize=52428800", "--nofile=256",
		"--cpu=" + strconv.Itoa(int(runLimit.Seconds())+10), "--", name}, args...)...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "TMPDIR=" + home, "DOTNET_CLI_HOME=" + home}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(uid), Gid: uint32(gid), Groups: []uint32{}}, Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) } // the whole group
	done := func() {
		_ = exec.Command("pkill", "-9", "-u", u.Uid).Run() // anything that left the group
		_ = os.RemoveAll(home)
	}
	return cmd, done, nil
}
