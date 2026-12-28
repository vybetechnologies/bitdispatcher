package auth

import (
	"testing"
	"time"
)

func TestRecoveryLifecycleLAS(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	s.now = func() time.Time { return now }
	addr := "test@example.invalid"
	if err = s.SaveAccount("officer", "Test", Admin, "temporary-12345", false, &addr, nil); err != nil {
		t.Fatal(err)
	}
	s.users["officer"].TOTP = "preserved"
	s.SetPolicy("off", 0, "LAS")
	se, need, err := s.SignIn(Request{Username: "officer", Password: "temporary-12345", Duty: DutyAdmin})
	if err != nil || need != nil || se == nil {
		t.Fatalf("password sign-in %v %v", need, err)
	}
	to, code := s.BeginRecovery("Officer")
	if to != addr || code == "" {
		t.Fatal("no code")
	}
	if _, again := s.BeginRecovery("officer"); again != "" {
		t.Fatal("no cooldown")
	}
	now = now.Add(11 * time.Minute)
	if s.FinishRecovery("officer", code, "new-password-123") == nil {
		t.Fatal("accepted expired code")
	}
	_, code = s.BeginRecovery("officer")
	if err = s.FinishRecovery("officer", code, "new-password-123"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Session(se.ID); ok {
		t.Fatal("old session survived")
	}
	if s.users["officer"].TOTP != "preserved" {
		t.Fatal("lost enrollment")
	}
	if s.FinishRecovery("officer", code, "another-password") == nil {
		t.Fatal("reused code")
	}
	if _, err = s.Login("officer", "new-password-123", "", ""); err != nil {
		t.Fatal(err)
	}
}
