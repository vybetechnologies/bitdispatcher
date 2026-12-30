package api

import (
	"bytes"
	"encoding/binary"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"time"
)

// Vapi loops this WAV during screening. Silent PCM avoids a lingering audible ring.
func centralHold(w http.ResponseWriter, r *http.Request) {
	const size = 16000 * 2
	data := make([]byte, 44+size)
	copy(data, "RIFF")
	copy(data[8:], "WAVEfmt ")
	copy(data[36:], "data")
	for offset, v := range map[int]uint32{4: size + 36, 16: 16, 20: 0x10001, 24: 16000, 28: 32000, 32: 0x100002, 40: size} {
		binary.LittleEndian.PutUint32(data[offset:], v)
	}
	w.Header().Set("Content-Type", "audio/wav")
	http.ServeContent(w, r, "hold.wav", time.Time{}, bytes.NewReader(data))
}

// Keep a distressed officer's radio quiet. Other on-duty mapped officers
// get a directed alert; existing CAD emergency notifications remain independent.
func centralPanicPages(st *cad.State, radios map[string]string, now time.Time) []map[string]string {
	var pages []map[string]string
	for key, em := range st.Emergencies {
		if em.Unit == "" || !em.AckedAt.IsZero() || em.Raised.After(now) {
			continue
		}
		if em.ChannelName == "Central radio distress" {
			if now.Sub(em.Raised) < 4*time.Minute {
				pages = append([]map[string]string{{"id": "priority-one-distress-" + key, "to": "channel", "text": "Priority one. All officers. Emergency traffic from " + centralSpell(em.Unit) + ". Check CAD immediately."}}, pages...)
			}
			continue
		}
		if em.ChannelName == cad.MissedChecks {
			if now.Sub(em.Raised) < 4*time.Minute {
				pages = append([]map[string]string{{"id": "priority-one-" + key, "to": "channel", "text": "Priority one. All officers, priority one. Officer emergency. " + centralSpell(em.Unit) + ". Three unanswered status checks. Check CAD for assignments and last known location."}}, pages...)
			}
			continue
		}
		for sender, id := range radios {
			u := st.Units[id]
			if u == nil || id == em.Unit || u.Status == cad.OutOfService || u.Emergency != "" {
				continue
			}
			age := now.Sub(em.Raised)
			slot := "initial"
			if age >= time.Minute {
				slot = "reminder"
			}
			pages = append(pages, map[string]string{"id": "panic-" + key + "-" + sender + "-" + slot, "to": sender, "text": "Central. Officer emergency. " + centralSpell(em.Unit) + ". Check CAD for location and acknowledge."})
		}
	}
	return pages
}
