package verify

import (
	"errors"
	"fmt"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"sync"
)

const firstInheritedFD = 3

var loopback = net.IPv4(127, 0, 0, 1)

// Listen refuses any socket not bound to 127.0.0.1 over IPv4. It takes systemd's inherited
// sockets when given, so checks arriving during a restart wait in the kernel's queue.
func Listen(ports []int) (map[int]net.Listener, error) {
	pid, fds := os.Getenv("LISTEN_PID"), os.Getenv("LISTEN_FDS")
	for _, v := range []string{"LISTEN_PID", "LISTEN_FDS", "LISTEN_FDNAMES"} {
		os.Unsetenv(v)
	}
	var ls []net.Listener
	var err error
	if pid != "" && pid == strconv.Itoa(os.Getpid()) {
		ls, err = inherit(fds)
	} else {
		ls, err = bind(ports)
	}
	if err != nil {
		return nil, err
	}
	byPort, err := match(ls, ports)
	if err != nil {
		closeAll(ls)
		return nil, err
	}
	return byPort, nil
}

func inherit(fds string) ([]net.Listener, error) {
	if runtime.GOOS == "windows" {
		return nil, errors.New("socket activation is not available on Windows")
	}
	n, err := strconv.Atoi(fds)
	if err != nil || n < 1 {
		return nil, errors.New("LISTEN_FDS must count at least one inherited socket")
	}
	var ls []net.Listener
	for fd := firstInheritedFD; fd < firstInheritedFD+n; fd++ {
		f := os.NewFile(uintptr(fd), "inherited socket")
		l, err := net.FileListener(f)
		f.Close()
		if err != nil {
			closeAll(ls)
			return nil, fmt.Errorf("inherited descriptor %d is not a listening socket", fd)
		}
		ls = append(ls, l)
	}
	return ls, nil
}

func bind(ports []int) ([]net.Listener, error) {
	var ls []net.Listener
	for _, p := range ports {
		l, err := net.Listen("tcp4", net.JoinHostPort(loopback.String(), strconv.Itoa(p)))
		if err != nil {
			closeAll(ls)
			return nil, err
		}
		ls = append(ls, l)
	}
	return ls, nil
}

func match(ls []net.Listener, ports []int) (map[int]net.Listener, error) {
	byPort := map[int]net.Listener{}
	for _, l := range ls {
		a, ok := l.Addr().(*net.TCPAddr)
		switch {
		case !ok:
			return nil, errors.New("an inherited socket is not a TCP socket")
		case len(a.IP) != net.IPv4len || !a.IP.Equal(loopback):
			return nil, fmt.Errorf("the socket on port %d is not bound to 127.0.0.1", a.Port)
		case !slices.Contains(ports, a.Port):
			return nil, fmt.Errorf("the socket on port %d matches no configured server", a.Port)
		case byPort[a.Port] != nil:
			return nil, fmt.Errorf("two sockets on port %d", a.Port)
		}
		byPort[a.Port] = l
	}
	for _, p := range ports {
		if byPort[p] == nil {
			return nil, fmt.Errorf("port %d has no socket", p)
		}
	}
	return byPort, nil
}

func closeAll(ls []net.Listener) {
	for _, l := range ls {
		l.Close()
	}
}

// LimitConnections leaves further connections in the kernel's queue while n are open, so a
// burst of local connections cannot exhaust the program's descriptors.
func LimitConnections(l net.Listener, n int) net.Listener {
	return &limitListener{Listener: l, slots: make(chan struct{}, n), done: make(chan struct{})}
}

type limitListener struct {
	net.Listener
	slots     chan struct{}
	done      chan struct{}
	closeOnce sync.Once
}

func (l *limitListener) Accept() (net.Conn, error) {
	select {
	case l.slots <- struct{}{}:
	case <-l.done:
		return nil, net.ErrClosed
	}
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	return &limitConn{Conn: c, release: func() { <-l.slots }}, nil
}

func (l *limitListener) Close() error {
	l.closeOnce.Do(func() { close(l.done) })
	return l.Listener.Close()
}

type limitConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *limitConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.release)
	return err
}
