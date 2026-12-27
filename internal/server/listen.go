package server

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
)

const maxConns = 64

// LoopbackAddr checks a TCP address for the service and returns it with
// localhost spelled as 127.0.0.1, not left to the resolver. Other loopback
// addresses are refused: omen.localhost never leads to them.
func LoopbackAddr(addr string) (canonical, port string, err error) {
	host, port, err := net.SplitHostPort(addr)
	if err == nil {
		if host == "localhost" {
			host = "127.0.0.1"
		}
		n, perr := strconv.ParseUint(port, 10, 16)
		if (host == "127.0.0.1" || host == "::1") && perr == nil {
			port = strconv.FormatUint(n, 10)
			return net.JoinHostPort(host, port), port, nil
		}
	}
	return "", "", fmt.Errorf("address %q is not a loopback address omen can use; give 127.0.0.1, localhost or [::1] and a port, like 127.0.0.1:7666", addr)
}

// listenLoopback takes the port on both loopback addresses. Browsers try ::1
// first for omen.localhost, so with only one held, another user could answer
// on the other.
func listenLoopback(addr string) (lns []net.Listener, port string, err error) {
	if _, port, err = LoopbackAddr(addr); err != nil {
		return nil, "", err
	}
	v4, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, "", err
	}
	_, port, _ = net.SplitHostPort(v4.Addr().String())
	v6, err := net.Listen("tcp6", net.JoinHostPort("::1", port))
	if err == nil {
		return []net.Listener{v4, v6}, port, nil
	}
	if errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EAFNOSUPPORT) { // no IPv6 on this host
		return []net.Listener{v4}, port, nil
	}
	_ = v4.Close()
	return nil, "", err
}

// limitListener closes connections beyond the slots it shares with its
// siblings: an idle or half-sent one holds memory before any request counts.
type limitListener struct {
	net.Listener
	slots chan struct{}
}

func (l limitListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		select {
		case l.slots <- struct{}{}:
			return &limitedConn{Conn: c, release: sync.OnceFunc(func() { <-l.slots })}, nil
		default:
			_ = c.Close()
		}
	}
}

type limitedConn struct {
	net.Conn
	release func()
}

func (c *limitedConn) Close() error {
	defer c.release()
	return c.Conn.Close()
}

// listenUnix makes the socket reachable by this user only. Closing the
// listener unlinks it.
func listenUnix(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(dir); err != nil {
		return nil, err
	} else if fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("socket directory %s must not be accessible to group or others (chmod 700)", dir)
	}
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%s exists and is not a socket", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, err
	}
	return ln, nil
}
