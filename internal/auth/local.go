package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/xlanor/tasplug/internal/store"
)

const (
	maxUsername  = 60
	minPassword  = 12
	maxPassword  = 256
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKey     = 32
)

var (
	errBadUser      = fmt.Errorf("choose a username up to %d characters and a password of %d to %d characters", maxUsername, minPassword, maxPassword)
	errWrongCode    = errors.New("that setup code is not right")
	errAlreadySetUp = errors.New("the local user already exists")
	errWrongLogin   = errors.New("wrong username or password")
)

type localUsers struct {
	store store.Store

	mu    sync.Mutex
	code  string
	guess sync.Mutex
}

func (l *localUsers) setupCode(ctx context.Context) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.currentCode(ctx)
}

func (l *localUsers) currentCode(ctx context.Context) (string, error) {
	exists, err := l.store.HasUser(ctx)
	if err != nil {
		return "", err
	}
	if exists {
		l.code = ""
		return "", nil
	}
	if l.code == "" {
		l.code = rand.Text()[:12]
		slog.Info("open the page to create the local user", "setup_code", l.code)
	}
	return l.code, nil
}

func (l *localUsers) create(ctx context.Context, code, username, password string) error {
	l.guess.Lock()
	defer l.guess.Unlock()
	l.mu.Lock()
	defer l.mu.Unlock()
	want, err := l.currentCode(ctx)
	if err != nil {
		return err
	}
	if want == "" {
		return errAlreadySetUp
	}
	if !equal(strings.ToUpper(strings.TrimSpace(code)), want) {
		return errWrongCode
	}
	length := utf8.RuneCountInString(password)
	if username == "" || username != strings.TrimSpace(username) || utf8.RuneCountInString(username) > maxUsername ||
		length < minPassword || length > maxPassword {
		return errBadUser
	}
	return l.store.AddUser(ctx, store.User{Name: username, PasswordHash: hashPassword(password)})
}

func (l *localUsers) check(ctx context.Context, username, password string) error {
	l.guess.Lock()
	defer l.guess.Unlock()
	user, err := l.store.User(ctx, username)
	if err != nil {
		return err
	}
	if user != nil && utf8.RuneCountInString(password) <= maxPassword && passwordMatches(password, user.PasswordHash) {
		return nil
	}
	time.Sleep(failureDelay)
	return errWrongLogin
}

func hashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	return encodeHash(password, salt, argonTime, argonMemory, argonThreads)
}

func encodeHash(password string, salt []byte, passes, memory uint32, threads uint8) string {
	key := argon2.IDKey([]byte(password), salt, passes, memory, threads, argonKey)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, memory, passes, threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

func passwordMatches(password, stored string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 6 {
		return false
	}
	var memory, passes uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &passes, &threads); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	return err == nil && equal(encodeHash(password, salt, passes, memory, threads), stored)
}
