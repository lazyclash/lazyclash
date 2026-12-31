package tun

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/process"
)

// UplinkIPv6Available performs the same packet-free lookup as IPv6Available,
// constrained to each candidate output. An unconstrained lookup can select the
// very tunnel we are trying to adapt, even when it is the only IPv6 route.
func UplinkIPv6Available(ctx context.Context, tunnel int) (bool, error) {
	links, err := net.Interfaces()
	if err != nil {
		return false, err
	}
	for _, link := range links {
		if link.Index == tunnel || link.Flags&(net.FlagUp|net.FlagLoopback) != net.FlagUp {
			continue
		}
		addrs, err := link.Addrs()
		if err != nil {
			return false, err
		}
		var candidates []netip.Addr
		for _, addr := range addrs {
			if p, err := netip.ParsePrefix(addr.String()); err == nil && usableIPv6Source(p.Addr()) {
				candidates = append(candidates, p.Addr())
			}
		}
		if len(candidates) == 0 {
			continue
		}
		d := net.Dialer{Control: func(_, _ string, c syscall.RawConn) error {
			// IPV6_UNICAST_IF takes an interface index in network byte order.
			index := binary.NativeEndian.Uint32(binary.BigEndian.AppendUint32(nil, uint32(link.Index)))
			var setErr error
			if err := c.Control(func(fd uintptr) {
				setErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_UNICAST_IF, int(index))
			}); err != nil {
				return err
			}
			return setErr
		}}
		source, err := ipv6Source(ctx, &d)
		if err != nil {
			if errors.Is(err, unix.ENETUNREACH) || errors.Is(err, unix.EHOSTUNREACH) || errors.Is(err, unix.EADDRNOTAVAIL) {
				continue
			}
			return false, err
		}
		if slices.Contains(candidates, source) {
			return true, nil
		}
	}
	return false, ctx.Err()
}

// Register before spawning the child, while the namespace is locked. A quick
// off/on can then never erase the first session's release notification.
// Reloads atomically replace the record. Only release unlinks its name.
func watchRelease(path string) (*os.File, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, err
	}
	const mask = unix.IN_DELETE | unix.IN_DELETE_SELF | unix.IN_MOVE_SELF | unix.IN_ONLYDIR | unix.IN_DONT_FOLLOW
	if _, err = unix.InotifyAddWatch(fd, filepath.Dir(path), mask); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}

// Each UID can own a separate record in each network namespace. Ignore
// deletes for other namespaces and temporary files in the same directory.
func sessionReleased(fd int, name string) (bool, error) {
	var buf [4096]byte
	n, err := unix.Read(fd, buf[:])
	if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	for data := buf[:n]; len(data) >= unix.SizeofInotifyEvent; {
		mask := binary.NativeEndian.Uint32(data[4:8])
		size := binary.NativeEndian.Uint32(data[12:16])
		data = data[unix.SizeofInotifyEvent:]
		if mask&unix.IN_DELETE == 0 || size > uint32(len(data)) || unix.ByteSliceToString(data[:size]) == name {
			return true, nil
		}
		data = data[size:]
	}
	return false, nil
}

// WatchNetwork coalesces link, address and route bursts. Notifications are
// hints only. Re-read current state after subscribing and after queue loss.
// Either releasing the active TUN or losing its core ends the watch. Tests
// without a managed session can pass nil for release.
func WatchNetwork(ctx context.Context, pid int, release *os.File, changed func(context.Context) error) error {
	pidfd, err := unix.PidfdOpen(pid, 0)
	if err == nil {
		defer unix.Close(pidfd)
	} else {
		// Some systemd hosts predate pidfds or disable them with seccomp.
		pidfd = -1
	}
	initial, err := process.ReadStat(pid)
	if err != nil {
		return err
	}
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_NONBLOCK|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	const groups = unix.RTMGRP_LINK | unix.RTMGRP_IPV6_IFADDR | unix.RTMGRP_IPV6_ROUTE | unix.RTMGRP_IPV4_ROUTE
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK, Groups: groups}); err != nil {
		return err
	}
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}, {Fd: int32(pidfd), Events: unix.POLLIN}}
	var record string
	if release != nil {
		registry, err := localRegistry()
		if err != nil {
			return err
		}
		record = filepath.Base(registry.path(os.Geteuid()))
		poll = append(poll, unix.PollFd{Fd: int32(release.Fd()), Events: unix.POLLIN})
	}
	const quiet = 800 * time.Millisecond
	const maxDelay = 3 * time.Second
	start := time.Now()
	due, limit := start.Add(quiet), start.Add(maxDelay)
	var retry bool
	for ctx.Err() == nil {
		// Bound cancellation latency for the manager's stop hook. On older
		// kernels without pidfds check the process start time as well.
		wait := time.Second
		if !due.IsZero() {
			wait = max(0, min(wait, time.Until(due)))
		}
		_, err := unix.Poll(poll, int(wait.Milliseconds())+1)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil || poll[1].Revents != 0 || ctx.Err() != nil {
			return err
		}
		if release != nil && poll[2].Revents != 0 {
			done, err := sessionReleased(int(poll[2].Fd), record)
			if err != nil || done {
				return err
			}
		}
		if pidfd < 0 {
			st, err := process.ReadStat(pid)
			if err != nil || st.StartTicks != initial.StartTicks || st.State == 'Z' {
				return nil
			}
		}
		if poll[0].Revents != 0 {
			_, _, err := unix.Recvfrom(fd, nil, unix.MSG_TRUNC)
			if err != nil && !errors.Is(err, unix.ENOBUFS) && !errors.Is(err, unix.EAGAIN) && !errors.Is(err, unix.EINTR) {
				return err
			}
			// Busy hosts can receive unrelated notifications continuously.
			// Bound the delay, and never let a failed reload's own link
			// notifications bypass the retry interval.
			if !retry {
				now := time.Now()
				if due.IsZero() {
					limit = now.Add(maxDelay)
				}
				due = now.Add(quiet)
				if due.After(limit) {
					due = limit
				}
			}
		}
		if !due.IsZero() && time.Now().After(due) {
			check, cancel := context.WithTimeout(ctx, 20*time.Second)
			err := changed(check)
			cancel()
			due = time.Time{}
			retry = err != nil
			if retry {
				due = time.Now().Add(10 * time.Second)
			}
		}
	}
	return nil
}
