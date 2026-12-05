//go:build windows

package testfakes

import (
	"errors"
	"fmt"
	"syscall"
)

// holdPort binds a TCP socket to a free port on 127.0.0.1 and never
// listens on it; release closes it. Without SO_REUSEADDR, no other socket
// can bind the port while it's held. (The net package has already started
// Winsock.)
func holdPort() (int, func(), error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, syscall.IPPROTO_TCP)
	if err != nil {
		return 0, nil, fmt.Errorf("socket: %w", err)
	}
	release := func() { _ = syscall.Closesocket(fd) }
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		release()
		return 0, nil, fmt.Errorf("bind: %w", err)
	}
	sa, err := syscall.Getsockname(fd)
	if err != nil {
		release()
		return 0, nil, fmt.Errorf("getsockname: %w", err)
	}
	in4, ok := sa.(*syscall.SockaddrInet4)
	if !ok {
		release()
		return 0, nil, errors.New("getsockname: not an IPv4 address")
	}
	return in4.Port, release, nil
}
