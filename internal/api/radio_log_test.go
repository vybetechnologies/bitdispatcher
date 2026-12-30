package api

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRadioEntryChecks(t *testing.T) {
	at := time.Now()
	r := entryRule("officer", at)
	due := r.due(at, time.Time{}, time.Time{})
	if due.Sub(at) != 2*time.Minute {
		t.Fatal(due)
	}
	w := welfareRound{Key: "entry", Next: due}
	for i := 2; i <= 4; i++ {
		now := at.Add(time.Duration(i) * time.Minute)
		if w.receipt(w.token(), now.Add(-time.Millisecond)) || !w.receipt(w.token(), now) {
			t.Fatal(i)
		}
	}
	if w.Next.Sub(at) != 5*time.Minute || w.receipt(w.token(), w.Next) {
		t.Fatal(w)
	}
	s := Server{DataDir: t.TempDir()}
	os.MkdirAll(s.clipDir(), 0700)
	file := filepath.Join(s.clipDir(), strings.Repeat("a", 32)+".ogg")
	os.WriteFile(file, []byte("test"), 0600)
	s.purgeRadio()
	if err := os.Chtimes(file, at, at.Add(-retention)); err != nil {
		t.Fatal(err)
	}
	s.purgeRadio()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
