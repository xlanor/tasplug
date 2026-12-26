package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"sync"
	"time"
)

const (
	appCallback   = "tasplug://signin?code="
	appCodeLength = time.Minute
)

type appCode struct {
	actor     string
	challenge string
	expires   time.Time
}

type appCodes struct {
	mu    sync.Mutex
	codes map[string]appCode
}

func newAppCodes() *appCodes { return &appCodes{codes: map[string]appCode{}} }

func (c *appCodes) issue(actor, challenge string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for code, issued := range c.codes {
		if now.After(issued.expires) {
			delete(c.codes, code)
		}
	}
	code := rand.Text()
	c.codes[code] = appCode{actor: actor, challenge: challenge, expires: now.Add(appCodeLength)}
	return code
}

func (c *appCodes) redeem(code, verifier string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	issued, found := c.codes[code]
	delete(c.codes, code)
	if !found || time.Now().After(issued.expires) {
		return "", false
	}
	sum := sha256.Sum256([]byte(verifier))
	return issued.actor, equal(base64.RawURLEncoding.EncodeToString(sum[:]), issued.challenge)
}

func validChallenge(challenge string) bool {
	raw, err := base64.RawURLEncoding.DecodeString(challenge)
	return err == nil && len(raw) == sha256.Size
}
