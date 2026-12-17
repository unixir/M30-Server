//go:build !linux

package sandbox

import (
	"os"
	"os/exec"
)

// Elsewhere (a developer's PC) code runs as the current user, unconfined: the server itself runs only on Linux.

func Own(dir string) error { return os.MkdirAll(dir, 0o755) }

func confine(cmd *exec.Cmd, _ string, _ Opts) (func(), error) {
	cmd.Env = append(os.Environ(), cmd.Env...) // Windows needs its own variables to start anything
	return func() {}, nil
}
