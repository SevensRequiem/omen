package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"net/http"
	"time"
)

// Both sides of `omen open` hold the token, so neither has to send it: the
// server proves it with a MAC over the client's challenge, and the client signs
// its own login code. The port is in both, so an omen on another port can't be
// made to answer for this one.

const (
	challengeLen = 32
	nonceLen     = 32
	codeLen      = 8 + nonceLen + sha256.Size
	codeLife     = time.Minute
	codeSkew     = 5 * time.Second
	maxUsedCodes = 64
)

func mac(token, purpose, port string, msg []byte) []byte {
	h := hmac.New(sha256.New, []byte(token))
	h.Write([]byte(purpose + "\n" + port + "\n"))
	h.Write(msg)
	return h.Sum(nil)
}

// Proof is the hex answer to a challenge from the server that holds token.
func Proof(token, port string, challenge []byte) string {
	return hex.EncodeToString(mac(token, "omen-server", port, challenge))
}

// NewCode makes a login code for the server on port: good once, for a minute.
func NewCode(token, port string) (string, error) {
	msg, err := binary.Append(nil, binary.BigEndian, time.Now().UnixNano())
	if err != nil {
		return "", err
	}
	nonce := make([]byte, nonceLen)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	msg = append(msg, nonce...)
	return base64.RawURLEncoding.EncodeToString(append(msg, mac(token, "omen-code", port, msg)...)), nil
}

// redeem accepts a genuine code once. Codes older than this process are
// refused, because the one before it may have accepted them already.
func (a *api) redeem(code string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(code)
	if a.token == "" || err != nil || len(raw) != codeLen {
		return false
	}
	msg := raw[:codeLen-sha256.Size]
	if !hmac.Equal(raw[len(msg):], mac(a.token, "omen-code", a.port, msg)) {
		return false
	}
	var ns int64
	if _, err := binary.Decode(msg, binary.BigEndian, &ns); err != nil {
		return false
	}
	return a.sessions.spend([nonceLen]byte(msg[8:]), time.Unix(0, ns))
}

// spend reports whether a code made at that time may be used now, and
// remembers its nonce until its age alone refuses it.
func (s *sessions) spend(nonce [nonceLen]byte, made time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := wallClock()
	for k, t := range s.spent {
		if now.Sub(t) > codeLife {
			delete(s.spent, k)
		}
	}
	// The start in today's clock: one corrected after boot must not lock codes out.
	started := now.Add(-time.Since(s.started))
	if made.Before(started) || now.Sub(made) > codeLife || made.Sub(now) > codeSkew {
		return false
	}
	if _, used := s.spent[nonce]; used || len(s.spent) >= maxUsedCodes {
		return false
	}
	s.spent[nonce] = made
	return true
}

func (a *api) proof(w http.ResponseWriter, r *http.Request) {
	challenge, err := hex.DecodeString(r.URL.Query().Get("challenge"))
	if err != nil || len(challenge) != challengeLen {
		writeErr(w, http.StatusBadRequest, "challenge must be 32 bytes in hex")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"proof": Proof(a.token, a.port, challenge)})
}
