package auth

import (
	"crypto/sha256"
	"errors"
	"net/mail"
	"strings"
	"time"
)

type resetRequest struct {
	digest   [32]byte
	issued   time.Time
	version  string
	attempts int
}

func validEmail(v string) bool {
	if v == "" {
		return true
	}
	a, err := mail.ParseAddress(v)
	return err == nil && len(v) <= 254 && a.Address == v && !strings.ContainsAny(v, "\r\n")
}

// Recovery codes are never saved to the account file or ledger.
func (s *Store) BeginRecovery(name string) (string, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.users[strings.ToLower(strings.TrimSpace(name))]
	if u == nil || u.Disabled || u.Demo || u.Email == "" || s.now().Sub(u.reset.issued) < time.Minute {
		return "", ""
	}
	code := RandomToken(18)
	u.reset = resetRequest{digest: sha256.Sum256([]byte(code)), issued: s.now(), version: credentialVersion(u)}
	return u.Email, code
}

func (s *Store) FinishRecovery(name, code, password string) error {
	s.mu.Lock()
	defer s.unlock()
	invalid := errors.New("invalid or expired recovery code")
	u := s.users[strings.ToLower(strings.TrimSpace(name))]
	if u == nil || u.Disabled || u.Demo || u.Email == "" || u.reset.attempts >= 5 || s.now().Sub(u.reset.issued) >= 10*time.Minute || u.reset.version != credentialVersion(u) {
		return invalid
	}
	if sha256.Sum256([]byte(code)) != u.reset.digest {
		u.reset.attempts++
		return invalid
	}
	if problem := CheckPassword(password); problem != "" {
		return errors.New(problem)
	}
	old := *u
	u.Salt = RandomToken(16)
	u.Iter = iterations
	u.Hash = hash(password, u.Salt, u.Iter)
	u.reset = resetRequest{}
	u.PendingTOTP = ""
	if err := s.save(); err != nil {
		*u = old
		return errors.New("could not update account")
	}
	delete(s.fails, u.Username)
	s.endSessionsOf(u.Username)
	return nil
}
