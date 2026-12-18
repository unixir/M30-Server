//go:build linux

package sandbox

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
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

// hostNet is the server's network namespace, as /proc/*/ns/net links read.
func hostNet() string {
	l, _ := os.Readlink("/proc/self/ns/net")
	return l
}

// killIn kills every process of uid in network namespace ns ("" = in any).
func killIn(uid int, ns string) {
	for range 5 { // again, for what forked meanwhile
		ents, _ := os.ReadDir("/proc")
		left := false
		for _, e := range ents {
			pid, err := strconv.Atoi(e.Name())
			if err != nil {
				continue
			}
			var st syscall.Stat_t
			if syscall.Stat("/proc/"+e.Name(), &st) != nil || int(st.Uid) != uid {
				continue
			}
			if l, _ := os.Readlink("/proc/" + e.Name() + "/ns/net"); ns != "" && l != ns {
				continue
			}
			_ = syscall.Kill(pid, syscall.SIGKILL)
			left = true
		}
		if !left {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// KillAll kills whatever the sandbox user runs: for the server's start, when apps of the last one may be left.
func KillAll() {
	if uid, _, err := lookup(); err == nil {
		killIn(uid, "")
	}
}

type netns struct {
	f  *os.File
	id string
}

func (n netns) close() {
	if n.f != nil {
		n.f.Close()
	}
}

// start starts the app in a new network namespace, whose loopback the server (root) brings up first. The thread
// that made the namespace is never unlocked, so it ends with its goroutine and no other code runs in that network.
func (a *App) start() error {
	errc := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		if err := syscall.Unshare(syscall.CLONE_NEWNET); err != nil {
			errc <- errors.New("can't make the app's network: " + err.Error())
			return
		}
		if err := loopbackUp(); err != nil {
			errc <- errors.New("can't start the app's localhost: " + err.Error())
			return
		}
		f, err := os.Open(fmt.Sprintf("/proc/self/task/%d/ns/net", syscall.Gettid()))
		if err != nil {
			errc <- err
			return
		}
		id, _ := os.Readlink(fmt.Sprintf("/proc/self/task/%d/ns/net", syscall.Gettid()))
		a.ns = netns{f, id}
		errc <- a.cmd.Start() // forked from this thread, so in its network
	}()
	return <-errc
}

// loopbackUp sets lo up over netlink, as ip does: Android's SELinux refuses the older SIOCSIFFLAGS ioctl.
func loopbackUp() error {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	msg := make([]byte, syscall.SizeofNlMsghdr+syscall.SizeofIfInfomsg)
	ne := binary.NativeEndian
	ne.PutUint32(msg[0:], uint32(len(msg)))
	ne.PutUint16(msg[4:], syscall.RTM_NEWLINK)
	ne.PutUint16(msg[6:], syscall.NLM_F_REQUEST|syscall.NLM_F_ACK)
	ne.PutUint32(msg[8:], 1) // sequence
	ifi := msg[syscall.SizeofNlMsghdr:]
	ne.PutUint32(ifi[4:], 1)               // index: lo is the only interface of a new namespace
	ne.PutUint32(ifi[8:], syscall.IFF_UP)  // flags
	ne.PutUint32(ifi[12:], syscall.IFF_UP) // what changes
	if err := syscall.Sendto(fd, msg, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	buf := make([]byte, 4096)
	n, _, err := syscall.Recvfrom(fd, buf, 0)
	if err != nil {
		return err
	}
	if n >= 20 && ne.Uint16(buf[4:]) == syscall.NLMSG_ERROR {
		if code := int32(ne.Uint32(buf[16:])); code != 0 {
			return syscall.Errno(-code)
		}
	}
	return nil
}

func (a *App) kill() {
	if uid, _, err := lookup(); err == nil && a.ns.id != "" {
		killIn(uid, a.ns.id)
	}
}

// dial connects from a thread moved into the app's network; the socket stays there after the thread ends.
func (a *App) dial(ctx context.Context, addr string) (net.Conn, error) {
	type res struct {
		c   net.Conn
		err error
	}
	ch := make(chan res, 1)
	go func() {
		runtime.LockOSThread() // never unlocked: see start
		if err := unix.Setns(int(a.ns.f.Fd()), unix.CLONE_NEWNET); err != nil {
			ch <- res{nil, err}
			return
		}
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", addr)
		ch <- res{c, err}
	}()
	r := <-ch
	return r.c, r.err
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
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) } // the whole group
	return func() { killIn(uid, hostNet()) }, nil                                        // and anything that left it, but not a running App

}
