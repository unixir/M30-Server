//go:build !linux

package sandbox

import (
	"context"
	"net"
	"os"
	"os/exec"
)

// Elsewhere (a developer's PC) code runs as the current user, unconfined: the server itself runs only on Linux.

func Own(dir string) error { return os.MkdirAll(dir, 0o755) }

func confine(cmd *exec.Cmd, _ string, _ Opts) (func(), error) {
	cmd.Env = append(os.Environ(), cmd.Env...) // Windows needs its own variables to start anything
	return func() {}, nil
}

type netns struct{}

func (netns) close() {}

func (a *App) start() error { return a.cmd.Start() }

func (a *App) kill() { _ = a.cmd.Process.Kill() }

func (a *App) dial(ctx context.Context, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

// KillAll is for the server's start: nothing to do here.
func KillAll() {}
