package api

import (
	"crypto/subtle"
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/ng911"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed central_codes.json
var centralBook []byte

type centralSite struct {
	Address  string
	Lat, Lon float64
	Units    []string
}
type centralConfig struct {
	Mode     string
	Channel  string
	Accounts map[string]string // authenticated Zello username -> CAD account
	Sites    []centralSite
}
type centralDesk struct {
	phoneAudio map[string]livePhone
	sync.Mutex
	screens     map[string]screenRequest
	ops         centralOps
	updates     map[string]dispatchUpdate
	checks      map[string]radioCheck
	config      centralConfig
	codes       map[string]string
	lastRadio   time.Time
	lastSpeech  time.Time
	lastPreview string
	seen        map[string]bool
}

var centralID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$")
var dangerWords = regexp.MustCompile("(?i)\\b(shoot\\w*|gun\\w*|weapon\\w*|knife|blood|bleeding|injur\\w*|fire|fight\\w*|assault\\w*|threat\\w*|attack\\w*|emergency|ambulance|medical|unconscious|overdose|danger\\w*|suicid\\w*|breaking in|robbery|bomb|help me)\\b")

const centralGreeting = "Central Dispatch. This is the automated dispatcher for Lakes Area Security. If this is an emergency, call nine one one now. LAS records this call and assigned officers may listen. How can I help you?"

var needsStaff = regexp.MustCompile(`(?i)\b(break.in|burglary|trespass\w*|suspicious person|intruder|confront\w*|theft|domestic|alarm|disturbance|unknown risk)\b`)

func centralSpell(id string) string {
	alphabet := strings.Fields("Alpha Bravo Charlie Delta Echo Foxtrot Golf Hotel India Juliett Kilo Lima Mike November Oscar Papa Quebec Romeo Sierra Tango Uniform Victor Whiskey X-ray Yankee Zulu")
	var words []string
	for _, v := range strings.ToUpper(id) {
		if v >= 'A' && v <= 'Z' {
			words = append(words, alphabet[v-'A'])
		} else if v >= '0' && v <= '9' {
			words = append(words, []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}[v-'0'])
		}
	}
	return strings.Join(words, " ")
}
func centralAddress(v string) string                    { return strings.ToUpper(strings.Join(strings.Fields(v), " ")) }
func (s *Server) centralPatrolUnits() map[string]string { return s.centralUnits(true) }
func (s *Server) centralDutyUnits() map[string]string   { return s.centralUnits(false) }
func (s *Server) centralUnits(patrolOnly bool) map[string]string {
	users := s.Auth.List()
	out := map[string]string{}
	s.Eng.Read(func(st *cad.State) {
		for _, user := range users {
			if user.Disabled || user.Demo || user.MDTUnit == "" || !slices.Contains(user.Duties, auth.DutyField) {
				continue
			}
			if u := st.Units[user.MDTUnit]; u != nil && (u.Type == "patrol" || !patrolOnly && (u.Type == "security-supervisor" || u.Type == "site")) {
				out[user.MDTUnit] = user.Username
			}
		}
	})
	return out
}
func (s *Server) centralRoutes() {
	if s.isTraining || s.DataDir == "" {
		return
	}
	d := &centralDesk{config: centralConfig{Mode: "off"}, seen: map[string]bool{}}
	if json.Unmarshal(centralBook, &d.codes) != nil {
		panic("invalid Central codebook")
	}
	s.mux.HandleFunc("GET /api/central/hold.wav", centralHold)
	d.operationRoutes(s)
	d.civilRadioRoutes(s)
	slog.Info("Central duty roster loaded", "eligible", len(s.centralDutyUnits()))
	file := filepath.Join(s.DataDir, "central.json")
	if b, err := os.ReadFile(file); err == nil {
		var c centralConfig
		if json.Unmarshal(b, &c) == nil {
			d.config = c
		}
	}
	phone, radio := os.Getenv("LAS_CENTRAL_VAPI"), os.Getenv("LAS_CENTRAL_RADIO")
	fallback := os.Getenv("LAS_CENTRAL_TRANSFER")
	ready := len(phone) >= 32 && len(radio) >= 32 && phone != radio && regexp.MustCompile("^\\+1[0-9]{10}$").MatchString(fallback)
	d.recordRoute(s)
	for id, w := range d.ops.Rounds {
		if w.Sent == 3 && w.Next.After(time.Now()) {
			d.scheduleEscalation(s, id, w)
		}
	}
	s.handle("GET /api/admin/central", auth.Admin, func(w http.ResponseWriter, r *http.Request, _ *auth.Session, _ cad.Actor) {
		d.Lock()
		defer d.Unlock()
		suffix := ""
		if len(fallback) >= 4 {
			suffix = fallback[len(fallback)-4:]
		}
		writeJSON(w, 200, map[string]any{"servers": s.processAccounts(), "civilRadios": d.ops.CivilRadios, "dutyUnits": s.centralDutyUnits(), "patrolUnits": s.centralPatrolUnits(), "config": d.config, "codes": d.codes, "greeting": centralGreeting, "radioOnline": time.Since(d.lastRadio) < 15*time.Second, "configured": ready, "preview": d.lastPreview, "speechVerified": time.Since(d.lastSpeech) < 10*time.Minute, "fallback": suffix})
	})
	s.handle("PUT /api/admin/central", auth.Admin, func(w http.ResponseWriter, r *http.Request, _ *auth.Session, a cad.Actor) {
		var c centralConfig
		if !readJSON(w, r, &c) {
			return
		}
		if !slices.Contains([]string{"off", "shadow", "live"}, c.Mode) || len(c.Accounts) > 200 || len(c.Sites) > 2000 {
			fail(w, 400, "Check Central settings")
			return
		}
		d.Lock()
		defer d.Unlock()
		if c.Mode == "live" && (!ready || c.Channel != d.config.Channel || !maps.Equal(c.Accounts, d.config.Accounts) || time.Since(d.lastSpeech) > 10*time.Minute || time.Since(d.lastRadio) > 15*time.Second || len(c.Accounts) == 0 || c.Channel == "") {
			fail(w, 409, "Save in simulation, transmit a recognized code through the mapped channel and verify the fallback first.")
			return
		}
		used := map[string]bool{}
		if c.Mode != "off" {
			for z, name := range c.Accounts {
				if d.civilOwner(z) != "" || strings.TrimSpace(z) == "" || name == "" || used[name] || s.Auth.MDTUnitFor(name) == "" {
					fail(w, 400, "Each radio must map to a distinct CAD user with a bound unit.")
					return
				}
				used[name] = true
			}
			patrol := s.centralPatrolUnits()
			sites := map[string]bool{}
			for _, v := range c.Sites {
				key := centralAddress(v.Address)
				if key == "" || sites[key] || v.Lat < 45 || v.Lat > 50 || v.Lon < -105 || v.Lon > -95 || len(v.Units) == 0 {
					fail(w, 400, "Use unique covered addresses with local coordinates and eligible units.")
					return
				}
				selected := map[string]bool{}
				for _, unit := range v.Units {
					if selected[unit] || patrol[unit] == "" || !used[patrol[unit]] {
						fail(w, 400, "Each site needs distinct patrol units with active radio mappings.")
						return
					}
					selected[unit] = true
				}
				sites[key] = true
			}
		}
		raw, _ := json.Marshal(c)
		if os.WriteFile(file+".new", raw, 0600) != nil || os.Rename(file+".new", file) != nil {
			fail(w, 500, "Could not save Central")
			return
		}
		if c.Mode == "off" || c.Channel != d.config.Channel || !maps.Equal(c.Accounts, d.config.Accounts) {
			d.lastSpeech = time.Time{}
			d.lastPreview = ""
			d.lastRadio = time.Time{}
		}
		d.checks = nil
		d.updates = nil
		d.config = c
		slog.Info("Central settings updated", "by", a.User, "mode", c.Mode)
		writeJSON(w, 200, c)
	})
	protect := func(token string, h func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if len(token) < 32 || phone == radio || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
				fail(w, 403, "Unavailable")
				return
			}
			d.Lock()
			defer d.Unlock()
			if d.config.Mode != "shadow" && d.config.Mode != "live" {
				fail(w, 503, "Central offline. Explain the limitation clearly.")
				return
			}
			h(w, r)
		}
	}
	s.radioRoutes()
	s.pictureRoute()
	d.listenRoute(s)
	s.phraseRoute()
	s.mux.HandleFunc("POST /api/central/update", protect(radio, func(w http.ResponseWriter, r *http.Request) { d.radioUpdate(s, w, r) }))
	s.mux.HandleFunc("POST /api/central/vapi", protect(phone, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Message struct {
				Type string
				Call struct {
					Type     string
					ID       string
					Monitor  struct{ ListenURL string }
					Customer struct{ Number string }
				}
				ToolCallList []struct {
					ID       string
					Function struct {
						Name      string
						Arguments json.RawMessage
					}
				}
			}
		}
		if !readJSON(w, r, &req) {
			return
		}
		m := req.Message
		if m.Type == "end-of-call-report" || m.Type == "transfer-destination-request" {
			for n, p := range d.phoneAudio {
				if p.ID == m.Call.ID {
					delete(d.phoneAudio, n)
				}
			}
			if m.Type == "end-of-call-report" {
				writeJSON(w, 200, map[string]any{})
				return
			}
		}
		if m.Type == "transfer-destination-request" {
			if m.Call.Type != "inboundPhoneCall" || !centralID.MatchString(m.Call.ID) {
				writeJSON(w, 200, map[string]string{"error": "Inbound only"})
				return
			}
			writeJSON(w, 200, d.screenDestination(s, m.Call.ID, m.Call.Customer.Number))
			return
		}
		if !centralID.MatchString(m.Call.ID) || len(m.ToolCallList) != 1 {
			fail(w, 400, "One call at a time")
			return
		}
		t := m.ToolCallList[0]
		var args centralCall
		raw := t.Function.Arguments
		var encoded string
		if json.Unmarshal(raw, &encoded) == nil {
			raw = []byte(encoded)
		}
		result := "CAD unavailable. Do not promise dispatch."
		if t.Function.Name == "screen_officer" {
			result = "Unable to connect. Offer to take a message."
			var x screenRequest
			if m.Call.Type == "inboundPhoneCall" && json.Unmarshal(raw, &x) == nil && !d.seen["screen-"+m.Call.ID] {
				if d.screens == nil {
					d.screens = map[string]screenRequest{}
				}
				for k, v := range d.screens {
					if time.Now().After(v.Expires) {
						delete(d.screens, k)
					}
				}
				delete(d.screens, m.Call.ID)
				x.Expires = time.Now().Add(45 * time.Second)
				if d.screenNumber(s, x, m.Call.Customer.Number) != "" {
					d.screens[m.Call.ID] = x
					result = "Ready. Invoke transferCall now with no destination. If caller returns, take a message."
				}
			}
		}
		if t.Function.Name == "submit_call" && json.Unmarshal(raw, &args) == nil {
			args.origin = m.Call.Customer.Number
			if m.Call.Type == "inboundPhoneCall" {
				args.inbound = true
				args.listen = m.Call.Monitor.ListenURL
			}
			result = d.take(s, m.Call.ID, args)
		}
		writeJSON(w, 200, map[string]any{"results": []map[string]string{{"toolCallId": t.ID, "result": result}}})
	}))
	s.mux.HandleFunc("POST /api/central/radio", protect(radio, func(w http.ResponseWriter, r *http.Request) {
		var x struct {
			Direct                                    bool
			Query                                     mdtLookupQuery
			ID, Channel, Sender, Code, Place, Claimed string
			At                                        int64
		}
		if !readJSON(w, r, &x) {
			return
		}
		if x.Channel == "" || x.Channel != d.config.Channel || !centralID.MatchString(x.ID) || time.Now().Unix()-x.At > 45 || x.At > time.Now().Unix()+5 || len(x.Place) > 180 {
			fail(w, 400, "Invalid transmission")
			return
		}
		if civil := d.civilOwner(x.Sender); civil != "" {
			d.civilRadio(s, w, r, civil, x.Sender, x.ID, x.Code, x.Query, x.Direct)
			return
		}
		unit := s.Auth.MDTUnitFor(d.config.Accounts[x.Sender])
		if x.Sender == "" || unit == "" {
			fail(w, 403, "Unmapped radio")
			return
		}
		if x.Claimed != "" && x.Claimed != unit && x.Code != "10-31" && x.Code != "10-57" {
			writeJSON(w, 200, map[string]any{"reply": "Central. Unit mismatch. Check your radio assignment.", "live": d.config.Mode == "live"})
			return
		}
		if strings.HasPrefix(x.Code, "desk-") {
			msg := d.dispatchRequest(s, x.Sender, unit, x.ID, x.Code, x.Place)
			writeJSON(w, 200, map[string]any{"reply": msg, "live": d.config.Mode == "live", "briefing": x.Code == "desk-status" || x.Code == "desk-assignment"})
			return
		}
		if strings.HasPrefix(x.Code, "records-") {
			msg := "Central. Simulation only. No search."
			if d.config.Mode == "live" {
				msg = d.records(s, x.Sender, unit, x.Code, x.Query, x.ID, x.Direct)
			}
			c := d.checks[x.Sender]
			writeJSON(w, 200, map[string]any{"reply": msg, "live": d.config.Mode == "live", "pendingCheck": !c.confirmed && c.direct == x.Direct && c.user == d.config.Accounts[x.Sender] && c.unit == unit && time.Now().Before(c.expires)})
			return
		}
		msg := d.respond(s, x.ID, unit, x.Code, x.Place)
		if d.config.Mode == "shadow" {
			d.lastPreview = unit + " · " + x.Code + " · " + msg
			if d.codes[x.Code] != "" {
				d.lastSpeech = time.Now()
			}
		}
		writeJSON(w, 200, map[string]any{"reply": msg, "live": d.config.Mode == "live"})
	}))
	s.mux.HandleFunc("POST /api/central/poll", protect(radio, func(w http.ResponseWriter, r *http.Request) {
		var x struct{ Channel, Delivered string }
		if !readJSON(w, r, &x) {
			return
		}
		if x.Channel == "" || x.Channel != d.config.Channel {
			fail(w, 403, "Channel mismatch")
			return
		}
		d.lastRadio = time.Now()
		assignments := map[string]string{}
		messages := []map[string]string{}
		if d.config.Mode == "live" {
			radios := map[string]string{}
			duty := s.centralDutyUnits()
			for sender, name := range d.config.Accounts {
				if id := s.Auth.MDTUnitFor(name); id != "" && duty[id] == name {
					radios[sender] = id
				}
			}
			checks := d.welfare(s, radios, x.Delivered, time.Now())
			s.Eng.Read(func(st *cad.State) {
				for sender, id := range radios {
					if d.civilOwner(sender) == "" {
						assignments[sender] = ""
						if u := st.Units[id]; u != nil {
							assignments[sender] = u.Incident
						}
					}
				}
				messages = append(messages, centralPanicPages(st, radios, time.Now())...)
			})
			messages = append(messages, checks...)
			for sender, name := range d.config.Accounts {
				id := s.Auth.MDTUnitFor(name)
				if id == "" {
					continue
				}
				s.Eng.Read(func(st *cad.State) {
					u := st.Units[id]
					if u == nil || u.Emergency != "" || radios[sender] != id {
						return
					}
					j := st.Incidents[u.Incident]
					if j == nil {
						return
					}
					for _, a := range j.Units {
						if a.Unit != id || !a.Cleared.IsZero() {
							continue
						}
						messages = append(messages, linkedNotices(st, j, sender, a.Dispatched, time.Now())...)
						age := time.Since(a.Dispatched)
						if age < 0 || age > 3*time.Minute {
							continue
						}
						key := fmt.Sprintf("%s-%s-%d", id, j.Number, a.Dispatched.UnixNano())
						if age <= 90*time.Second {
							if note := radioWarnings(st, j); note != "" {
								messages = append(messages, map[string]string{"id": "warnings-" + key, "to": sender, "text": centralSpell(id) + ". " + note + " Review CAD before contact."})
							}
						}
						if !a.Acked.IsZero() || u.Status != cad.Dispatched {
							continue
						}
						if age > 90*time.Second {
							if !d.seen[key] {
								d.seen[key] = true
								go centralNotice(s, "Unacknowledged dispatch "+j.Number)
							}
							continue
						}
						messages = append(messages, map[string]string{"id": key, "to": sender, "text": centralSpell(id) + ", Central. New assignment. Check your terminal and acknowledge."})
					}
				})
			}
		}
		civil := d.civilAnnouncements(s, &messages)
		writeJSON(w, 200, map[string]any{"messages": messages, "mode": d.config.Mode, "civil": civil, "assignments": assignments})
	}))
}

type centralCall struct {
	inbound                                           bool
	listen                                            string
	Address, Name, Callback, Summary, Kind, Recipient string
	origin                                            string
	CallbackRequested, Confirmed, Safe                bool
}

func centralNotice(_ *Server, subject string) {
	slog.Warn("Central handoff", "event", subject)
}
func (d *centralDesk) take(s *Server, id string, x centralCall) string {
	urgent := !x.Safe || x.Kind == "emergency" || dangerWords.MatchString(x.Summary)
	if d.config.Mode != "live" {
		d.lastPreview = "Phone intake received in simulation. No incident created."
		return "Simulation only. No dispatch. Explain the limitation clearly."
	}
	if len(x.Recipient) > 100 || len(x.Address) > 240 || len(x.Callback) > 40 || len(x.Summary) > 1800 || len(x.Name) > 120 || strings.TrimSpace(x.Summary) == "" {
		return "Explain the limitation clearly. No CAD confirmation."
	}
	n := cad.NewIncident{Type: "OTHER", Priority: 3, Location: &ng911.Location{Address: x.Address}, Caller: &cad.Caller{Name: x.Name, Callback: x.Callback}, Narrative: "Central telephone intake · " + x.Summary}
	label := map[string]string{"report": "Report number request", "officer": "Officer message", "supervisor": "Supervisor request", "information": "Information request"}[x.Kind]
	if label != "" && !urgent {
		n.Priority = 5
		n.Location = nil
		n.Narrative = label + " - " + strings.Join(strings.Fields(x.Recipient), " ") + " - " + x.Summary
	}
	allow := map[string]bool{}
	if urgent {
		n.Priority = 1
	} else if x.Kind == "patrol" && !needsStaff.MatchString(x.Summary) && x.Confirmed && x.Callback != "" && time.Since(d.lastRadio) < 15*time.Second {
		matchedSite := false
		for _, site := range d.config.Sites {
			if centralAddress(site.Address) != centralAddress(x.Address) {
				continue
			}
			matchedSite = true
			n.Type = "PATROL"
			n.Priority = 4
			n.LocVerified = true
			n.Location = &ng911.Location{Address: site.Address, Lat: &site.Lat, Lon: &site.Lon}
			patrol := s.centralPatrolUnits()
			for _, account := range d.config.Accounts {
				unit := s.Auth.MDTUnitFor(account)
				if patrol[unit] != account {
					continue
				}
				if unit != "" && slices.Contains(site.Units, unit) {
					allow[unit] = true
				}
			}
			break
		}
		if !matchedSite && centralServiceAddress(x.Address) && len(regexp.MustCompile("[^0-9]").ReplaceAllString(x.Callback, "")) >= 10 {
			n.Type = "PATROL"
			n.Priority = 4
			n.Narrative += " · Caller confirmed address. No map pin. Verify route before travel."
			patrol := s.centralPatrolUnits()
			for _, account := range d.config.Accounts {
				unit := s.Auth.MDTUnitFor(account)
				if unit != "" && patrol[unit] == account {
					allow[unit] = true
				}
			}
		}
	}
	number, _, err := s.Eng.CentralIntake(id, n, allow, n.Type == "PATROL" && !n.LocVerified)
	if number != "" && x.inbound && label == "" {
		d.bindPhone(number, id, x.listen, time.Now())
	}
	if number != "" && x.CallbackRequested {
		d.callback(s, number, x)
	}
	if label != "" && !urgent {
		if number == "" || err != nil {
			return "The message was not confirmed. Do not promise follow-up."
		}
		if !d.seen["call-"+id] {
			d.seen["call-"+id] = true
			centralNotice(s, label+" "+number)
		}
		return "Message logged. Today's message reference is " + number + ". This is not a prior report number. No officer was dispatched. Do not promise delivery or callback timing."
	}
	if number != "" && !urgent && err == nil {
		var reply string
		s.Eng.Read(func(st *cad.State) { reply = centralQueueReply(st, number) })
		if reply != "" {
			if strings.Contains(reply, "waiting for assignment") && !d.seen["call-"+id] {
				d.seen["call-"+id] = true
				centralNotice(s, "Review phone call "+number)
			}
			return reply
		}
	}
	if !d.seen["call-"+id] {
		d.seen["call-"+id] = true
		centralNotice(s, "Review phone call "+number)
	}
	if urgent {
		return "Tell the caller to call 911 immediately for danger or medical emergencies. LAS is private security. Never claim public responders were sent."
	}
	return "Explain the limitation clearly. No confirmed assignment."
}
func (d *centralDesk) respond(s *Server, id, unit, code, place string) string {
	prefix := centralSpell(unit) + ", Central. "
	if code == "unclear" && d.config.Mode == "live" {
		return prefix + "Ten nine."
	}
	if d.codes[code] == "" {
		return prefix + "Ten nine."
	}
	if d.config.Mode != "live" {
		return "Simulation only. " + d.codes[code]
	}
	switch code {
	case "10-45", "10-55", "10-90":
		centralNotice(s, unit+" "+code+" "+d.codes[code])
		return prefix + "Request logged. Contact the duty supervisor directly. No response confirmed."
	case "10-36":
		loc, err := time.LoadLocation("America/Chicago")
		if err == nil {
			return prefix + time.Now().In(loc).Format("15 04") + " Central time."
		}
	case "10-09", "10-68":
		msg := "No active assignment."
		s.Eng.Read(func(st *cad.State) {
			if u := st.Units[unit]; u != nil && u.Incident != "" {
				msg = "Assignment " + u.Incident + ". Review your terminal."
			}
		})
		return prefix + msg
	case "10-01", "10-02", "10-11", "10-23":
		return prefix + "Ten four."
	}
	reply, err := s.Eng.CentralRadio(id, unit, code, place)
	if err == nil {
		return prefix + reply
	}
	centralNotice(s, unit+" "+code+" needs review")
	return prefix + "Contact the duty supervisor. No automatic change confirmed."
}
