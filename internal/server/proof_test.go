package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

// rfc2104 is HMAC-SHA256 written out from its definition, so these tests don't
// lean on the code they check. The 64-byte token is exactly one block.
func rfc2104(token, msg string) []byte {
	inner, outer := []byte(token), []byte(token)
	for i := range inner {
		inner[i] ^= 0x36
		outer[i] ^= 0x5c
	}
	in := sha256.Sum256(append(inner, msg...))
	out := sha256.Sum256(append(outer, in[:]...))
	return out[:]
}

func TestProof(t *testing.T) {
	h := newHandler(nil)
	challenge := strings.Repeat("\x00\x7f\x80\xff", 8)
	target := "/v1/proof?challenge=" + hex.EncodeToString([]byte(challenge))
	want := `{"proof":"` + hex.EncodeToString(rfc2104(testToken, "omen-server\n7666\n"+challenge)) + `"}` + "\n"
	if w := send(h, "GET", target, "", nil); w.Code != 200 || w.Body.String() != want {
		t.Errorf("status %d, body %s, want %s", w.Code, w.Body, want)
	}
	for _, bad := range []string{"", "?challenge=", "?challenge=" + strings.Repeat("0", 62), "?challenge=" + strings.Repeat("0", 66), "?challenge=" + strings.Repeat("x", 64)} {
		if w := send(h, "GET", "/v1/proof"+bad, "", nil); w.Code != 400 {
			t.Errorf("%q: status %d", bad, w.Code)
		}
	}
	if w := send(h, "GET", target, "", map[string]string{"Sec-Fetch-Site": "cross-site"}); w.Code != 403 {
		t.Errorf("another site asked for a proof: status %d", w.Code)
	}
}

func TestCodeVector(t *testing.T) {
	made := func(at time.Time, nonce string) string {
		msg := string(binary.BigEndian.AppendUint64(nil, uint64(at.UnixNano()))) + nonce // #nosec G115 -- a time after 1970
		return base64.RawURLEncoding.EncodeToString([]byte(msg + string(rfc2104(testToken, "omen-code\n7666\n"+msg))))
	}
	raw, err := base64.RawURLEncoding.DecodeString(newCode(t))
	if err != nil || len(raw) != 72 {
		t.Fatalf("%d bytes, %v", len(raw), err)
	}
	if string(raw[40:]) != string(rfc2104(testToken, "omen-code\n7666\n"+string(raw[:40]))) {
		t.Error("the code's MAC is not the documented one")
	}
	synctest.Test(t, func(t *testing.T) {
		h := newHandler(nil)
		time.Sleep(2 * time.Minute)
		for i, c := range []struct {
			offset time.Duration
			status int
		}{{0, 200}, {-codeLife, 200}, {-codeLife - 1, 401}, {codeSkew, 200}, {codeSkew + 1, 401}} {
			code := made(time.Now().Add(c.offset), strings.Repeat(string(rune('a'+i)), 32))
			for _, status := range []int{c.status, 401} { // the second time is a replay
				if w := send(h, "POST", "/v1/session", `{"code":"`+code+`"}`, fromPage); w.Code != status {
					t.Errorf("made %v from now: status %d, want %d", c.offset, w.Code, status)
				}
			}
		}
	})
	// Without a token there is no key, and anyone could sign.
	a := &api{port: "7666", sessions: newSessions()}
	code, err := NewCode("", "7666")
	if err != nil || a.redeem(code) {
		t.Error("a code signed with an empty token was accepted", err)
	}
}

func hasIPv6(t *testing.T) {
	t.Helper()
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 loopback here:", err)
	}
	_ = l.Close()
}

func TestServesBothLoopbacks(t *testing.T) {
	hasIPv6(t)
	for _, given := range []string{"127.0.0.1", "localhost", "[::1]"} {
		lns, port, err := listenLoopback(given + ":0")
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range lns {
			_ = l.Close()
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- Serve(ctx, given+":"+port, nil, slog.New(slog.DiscardHandler), testToken, "dev")
		}()
		c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
		for _, host := range []string{"127.0.0.1", "[::1]"} {
			var res *http.Response
			for range 200 {
				if res, err = c.Get("http://" + host + ":" + port + "/healthz"); err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err != nil {
				t.Fatalf("given %s, asked %s: %v", given, host, err)
			}
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if res.StatusCode != 200 {
				t.Errorf("given %s, asked %s: status %d", given, host, res.StatusCode)
			}
		}
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

func TestRefusesAHalfTakenPort(t *testing.T) {
	hasIPv6(t)
	for _, taken := range []string{"127.0.0.1", "::1"} {
		stranger, err := net.Listen("tcp", net.JoinHostPort(taken, "0"))
		if err != nil {
			t.Fatal(err)
		}
		_, port, _ := net.SplitHostPort(stranger.Addr().String())
		err = Serve(t.Context(), "127.0.0.1:"+port, nil, slog.New(slog.DiscardHandler), testToken, "dev")
		if !errors.Is(err, syscall.EADDRINUSE) {
			t.Errorf("%s taken: %v", taken, err)
		}
		_ = stranger.Close()
		// Nothing of the failed start is left listening.
		lns, _, err := listenLoopback("127.0.0.1:" + port)
		if err != nil {
			t.Errorf("after %s was freed: %v", taken, err)
		}
		for _, l := range lns {
			_ = l.Close()
		}
	}
}

func TestConnectionLimit(t *testing.T) {
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = inner.Close() }()
	l := limitListener{inner, make(chan struct{}, 1)}
	accepted := make(chan net.Conn, 4)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()
	dial := func() net.Conn {
		c, err := net.Dial("tcp", inner.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
		return c
	}
	dial()
	first := <-accepted
	if _, err := dial().Read(make([]byte, 1)); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the excess connection was kept: %v", err)
	}
	_ = first.Close()
	_ = first.Close() // must free one slot, not two
	dial()
	second := <-accepted
	if len(l.slots) != 1 {
		t.Errorf("%d slots in use", len(l.slots))
	}
	_ = second.Close()
}
