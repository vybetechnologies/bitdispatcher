package api

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"github.com/biodream-llc/bitdispatcher/internal/textract"
	"github.com/go-pdf/fpdf"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

var civilNumber = regexp.MustCompile(`(?i)(?:case|file|docket)[ .]*(?:number|no[.]?)?[ #:]*([a-z0-9][a-z0-9-]{4,38})`)

func (s *Server) civilDocumentRoutes() {
	s.handle("POST /api/civil/jobs/{id}/scan", auth.Process, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		var b struct{ Photo string }
		if !readJSON(w, r, &b) {
			return
		}
		ok := false
		s.Eng.Read(func(st *cad.State) { ok = st.Civil.Jobs[r.PathValue("id")].ActiveFor(se.Username) })
		if !ok {
			fail(w, 403, "an accepted job is required")
			return
		}
		if b.Photo == "" || cad.ValidatePersonRecordDetails(&cad.Person{Photo: b.Photo}) != nil {
			fail(w, 400, "choose a document photo")
			return
		}
		_, content, _ := strings.Cut(b.Photo, ",")
		raw, _ := base64.StdEncoding.DecodeString(content)
		text, err := textract.Extract(r.Context(), "image/jpeg", raw, textract.Options{OCR: true, Timeout: 12 * time.Second})
		if err != nil {
			fail(w, 422, "OCR unavailable. Enter the case number manually.")
			return
		}
		number := ""
		if match := civilNumber.FindStringSubmatch(text); len(match) > 1 {
			number = match[1]
		}
		writeJSON(w, 200, map[string]string{"number": number})
	})
	s.handle("GET /api/civil/jobs/{id}/proof", auth.Process, s.civilProof)
	s.handle("GET /api/civil/manage/{id}/proof", auth.Dispatcher, s.civilProof)
	s.handle("POST /api/civil/manage/{id}/proof", auth.Supervisor, s.civilProof)
}

func (s *Server) civilProof(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
	var j cad.CivilJob
	s.Eng.Read(func(st *cad.State) {
		p := st.Civil.Jobs[r.PathValue("id")]
		if p != nil && p.Status == "Served" && (strings.HasPrefix(r.URL.Path, "/api/civil/manage/") || se.Username == p.Assigned) {
			j = *p
			j.History = append([]cad.CivilAction{}, p.History...)
		}
	})
	if j.ID == "" {
		fail(w, 404, "proof unavailable")
		return
	}
	pdf, signed, err := civilPDF(j)
	if err != nil {
		fail(w, 500, "could not generate proof")
		return
	}
	filename := j.ID + "-proof.pdf"
	if r.Method == "GET" {
		if err := s.Eng.Record(a, cad.EvRecordsViewed, map[string]string{"what": "civil proof PDF", "job": j.ID}); err != nil {
			writeErr(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", "attachment; filename="+filename)
		w.Write(pdf)
		return
	}
	var b struct{ To string }
	if !readJSON(w, r, &b) {
		return
	}
	addr, err := mail.ParseAddress(b.To)
	if err != nil || addr.Address != b.To || !signed || s.mailer == nil {
		fail(w, 422, "a signed record, valid recipient and configured mail are required")
		return
	}
	log := func(result string) error {
		return s.Eng.Civil(a, cad.CivilAction{Key: auth.RandomToken(16), Kind: "Delivery", Job: j.ID, User: j.Assigned, Note: b.To, Result: result}, true)
	}
	if err := log("Requested"); err != nil {
		writeErr(w, err)
		return
	}
	if err := s.mailer.sendFile(r.Context(), b.To, "Lakes Area Security — proof of service "+j.ID, "Please see the attached service record.", filename, base64.StdEncoding.EncodeToString(pdf)); err != nil {
		_ = log("Unconfirmed")
		fail(w, 502, "mail submission not confirmed")
		return
	}
	done(w, log("Accepted by email provider"))
}

func civilPDF(j cad.CivilJob) ([]byte, bool, error) {
	return renderCivilPDF(j, false)
}
func clientCivilPDF(j cad.CivilJob) ([]byte, bool, error) { return renderCivilPDF(j, true) }
func renderCivilPDF(j cad.CivilJob, client bool) ([]byte, bool, error) {
	pdf := fpdf.New("P", "mm", "Letter", "")
	pdf.AddPage()
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	line := func(v string) { pdf.MultiCell(0, 6, tr(v), "", "L", false) }
	var sig *cad.CivilAction
	for i := range j.History {
		if j.History[i].Kind == "Signature" {
			sig = &j.History[i]
		}
	}
	pdf.SetFont("Helvetica", "B", 15)
	if client && j.Status == "Returned" {
		line("Lakes Area Security | Non-service report")
	} else {
		line("Lakes Area Security | Affidavit of service")
	}
	pdf.SetFont("Helvetica", "", 11)
	if sig == nil && !client {
		line("UNSIGNED DRAFT")
	}
	line(j.ID + " | " + j.Caption + " | " + j.Court + " | " + j.Number)
	line(j.Document + " | " + j.Subject + " | Assigned address: " + j.Home)
	for i, x := range j.History {
		if x.Kind != "Attempt" {
			continue
		}
		pdf.Ln(4)
		line(x.Result + " | " + x.By + " | Recorded " + x.At.UTC().Format(time.RFC3339))
		if !x.Captured.IsZero() {
			line("Device time: " + x.Captured.UTC().Format(time.RFC3339))
		}
		if client {
			continue
		}
		if x.GPS != nil {
			line(fmt.Sprintf("Reported GPS: %.6f, %.6f (+/- %.0f m) at %s", x.GPS.Lat, x.GPS.Lon, x.GPS.Accuracy, x.GPS.At.UTC().Format(time.RFC3339)))
		} else {
			line("GPS unavailable")
		}
		line(x.Note)
		if x.Photo != "" {
			header, content, _ := strings.Cut(x.Photo, ",")
			raw, _ := base64.StdEncoding.DecodeString(content)
			format := "JPG"
			if strings.Contains(header, "png") {
				format = "PNG"
			}
			name := fmt.Sprintf("evidence%d", i)
			info := pdf.RegisterImageOptionsReader(name, fpdf.ImageOptions{ImageType: format}, bytes.NewReader(raw))
			if info != nil {
				w, h := info.Extent()
				width := min(100., 95*w/h)
				pdf.Image(name, 10, pdf.GetY(), width, 0, true, format, 0, "")
			}
		}
	}
	if sig != nil {
		pdf.Ln(6)
		line("I attest that this service record is accurate.")
		line("Signed electronically by " + sig.Note + " (" + sig.By + ") | " + sig.At.UTC().Format(time.RFC3339))
	}
	var out bytes.Buffer
	err := pdf.Output(&out)
	return out.Bytes(), sig != nil, err
}
