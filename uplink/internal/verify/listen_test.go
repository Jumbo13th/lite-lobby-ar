package verify

import (
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

type fakeListener struct{ addr net.Addr }

func (f fakeListener) Accept() (net.Conn, error) { return nil, net.ErrClosed }
func (f fakeListener) Close() error              { return nil }
func (f fakeListener) Addr() net.Addr            { return f.addr }

func tcp(ip string, port int) net.Listener {
	return fakeListener{&net.TCPAddr{IP: net.ParseIP(ip), Port: port}}
}

func tcp4(ip string, port int) net.Listener {
	return fakeListener{&net.TCPAddr{IP: net.ParseIP(ip).To4(), Port: port}}
}

func TestMatchAcceptsOnlyLoopbackIPv4OnConfiguredPorts(t *testing.T) {
	ports := []int{18101, 18102}
	if _, err := match([]net.Listener{tcp4("127.0.0.1", 18102), tcp4("127.0.0.1", 18101)}, ports); err != nil {
		t.Fatalf("loopback sockets refused: %v", err)
	}
	cases := map[string][]net.Listener{
		"wildcard":          {tcp4("0.0.0.0", 18101), tcp4("127.0.0.1", 18102)},
		"another address":   {tcp4("192.0.2.10", 18101), tcp4("127.0.0.1", 18102)},
		"other loopback":    {tcp4("127.0.0.2", 18101), tcp4("127.0.0.1", 18102)},
		"ipv6 loopback":     {tcp("::1", 18101), tcp4("127.0.0.1", 18102)},
		"ipv6 wildcard":     {tcp("::", 18101), tcp4("127.0.0.1", 18102)},
		"v4-mapped ipv6":    {tcp("::ffff:127.0.0.1", 18101), tcp4("127.0.0.1", 18102)},
		"port missing":      {tcp4("127.0.0.1", 18101)},
		"unconfigured port": {tcp4("127.0.0.1", 18101), tcp4("127.0.0.1", 18102), tcp4("127.0.0.1", 18103)},
		"same port twice":   {tcp4("127.0.0.1", 18101), tcp4("127.0.0.1", 18101), tcp4("127.0.0.1", 18102)},
		"not tcp":           {fakeListener{&net.UnixAddr{Name: "/run/x.sock", Net: "unix"}}, tcp4("127.0.0.1", 18102)},
	}
	for name, ls := range cases {
		_, err := match(ls, ports)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if name == "another address" && strings.Contains(err.Error(), "192.0.2.10") {
			t.Errorf("the refusal names the bound address: %v", err)
		}
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestListenBindsLoopback(t *testing.T) {
	ports := []int{freePort(t), freePort(t)}
	ls, err := Listen(ports)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ports {
		a := ls[p].Addr().(*net.TCPAddr)
		if a.String() != "127.0.0.1:"+strconv.Itoa(p) || len(a.IP) != net.IPv4len {
			t.Errorf("port %d bound to %v", p, a)
		}
		ls[p].Close()
	}
}

func TestSocketActivationIsRefusedOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("inherited sockets are tested by the command's tests")
	}
	t.Setenv("LISTEN_PID", strconv.Itoa(os.Getpid()))
	t.Setenv("LISTEN_FDS", "1")
	if _, err := Listen([]int{freePort(t)}); err == nil {
		t.Fatal("socket activation accepted on Windows")
	}
}

func TestLimitConnectionsQueuesTheRest(t *testing.T) {
	inner, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := LimitConnections(inner, 2)
	defer l.Close()
	accepted := make(chan net.Conn, 3)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	for range 3 {
		c, err := net.Dial("tcp4", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	first, second := <-accepted, <-accepted
	select {
	case <-accepted:
		t.Fatal("a third connection accepted while two are open")
	case <-time.After(200 * time.Millisecond):
	}
	first.Close()
	first.Close()
	select {
	case c := <-accepted:
		c.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("the queued connection not accepted after one closed")
	}
	second.Close()
}
