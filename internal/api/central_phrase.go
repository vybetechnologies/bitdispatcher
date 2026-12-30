package api

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

type phraseVerifier struct{ Salt, Key []byte }

var phraseWords = regexp.MustCompile("^[a-z]+( [a-z]+){3,9}$")

func phraseKey(raw string, salt []byte) ([]byte, error) {
	p := strings.Join(strings.Fields(strings.ToLower(raw)), " ")
	if len(p) > 120 || !phraseWords.MatchString(p) {
		return nil, fmt.Errorf("use four to ten words")
	}
	return pbkdf2.Key(sha256.New, p, salt, 600000, 32)
}

// Enrollment and typed rehearsal only. No audio, dispatch, or alert side effects.
func (s *Server) phraseRoute() {
	var mu sync.Mutex
	s.handle("POST /api/mdt/duress-rehearsal", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		w.Header().Set("Cache-Control", "no-store")
		unit, ok := s.mdtUnit(w, r, se)
		if !ok {
			return
		}
		if unit == "" || s.centralDutyUnits()[unit] != se.Username {
			fail(w, 403, "Field assignment required")
			return
		}
		var x struct{ Action, Phrase string }
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if !readJSON(w, r, &x) {
			return
		}
		dir := filepath.Join(s.DataDir, "duress-rehearsal")
		file := fmt.Sprintf("%x.json", sha256.Sum256([]byte(se.Username)))
		mu.Lock()
		defer mu.Unlock()
		var v phraseVerifier
		switch x.Action {
		case "save":
			v.Salt = make([]byte, 32)
			rand.Read(v.Salt)
			key, err := phraseKey(x.Phrase, v.Salt)
			if err != nil {
				fail(w, 400, "Use four to ten English words without punctuation")
				return
			}
			v.Key = key
			b, _ := json.Marshal(v)
			if writeFileAtomic(dir, file, b) != nil {
				fail(w, 500, "Unable to save phrase")
				return
			}
		case "verify":
			b, err := os.ReadFile(filepath.Join(dir, file))
			if err != nil || json.Unmarshal(b, &v) != nil || len(v.Salt) != 32 || len(v.Key) != 32 {
				fail(w, 400, "Save a phrase first")
				return
			}
			key, err := phraseKey(x.Phrase, v.Salt)
			if err != nil || subtle.ConstantTimeCompare(v.Key, key) != 1 {
				fail(w, 400, "Phrase did not match")
				return
			}
		default:
			fail(w, 400, "Unknown action")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true, "live": false})
	})
}
