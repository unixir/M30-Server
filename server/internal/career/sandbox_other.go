//go:build !linux

package career

import (
	"context"
	"os/exec"
)

// sandboxed on other systems (a developer's PC) runs the tool as the current user, unconfined: the server itself
// only runs on Linux, where sandbox_linux.go confines it.
func sandboxed(ctx context.Context, name string, args ...string) (*exec.Cmd, func(), error) {
	return exec.CommandContext(ctx, name, args...), func() {}, nil
}
