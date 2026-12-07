package api

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"html/template"
	"net/http"
	"time"
	_ "time/tzdata"
)

var citationPrint = template.Must(template.New("citation").Funcs(template.FuncMap{"authority": citationAuthorityTitle, "stamp": citationStamp, "money": func(cents int64) string { return formatCitationMoney(cents) }}).Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.Number}} · Lakes Area Security</title><style>
@page{size:letter;margin:14mm}*{box-sizing:border-box}body{font:12px Arial,sans-serif;color:#111;margin:0;background:#e8edf2}.sheet{max-width:800px;margin:25px auto;background:white;padding:30px;border:1px solid #bac3cf}header{display:flex;gap:15px;border-bottom:5px solid #c69a31;padding-bottom:14px;align-items:center}header img{width:65px;height:65px;object-fit:contain}h1{font-size:23px;margin:0}h2{font-size:13px;background:#112840;color:white;padding:8px;margin:16px 0 8px;text-transform:uppercase;letter-spacing:1px}.number{font:bold 20px monospace;text-align:right;margin-left:auto}.grid{display:grid;grid-template-columns:1fr 1fr;gap:12px}label{font-size:10px;text-transform:uppercase;color:#555;display:block}p{white-space:pre-wrap;overflow-wrap:anywhere;margin:5px 0}table{width:100%;border-collapse:collapse}th,td{border:1px solid #777;padding:8px;text-align:left;vertical-align:top;overflow-wrap:anywhere}tr{break-inside:avoid}.total{font:bold 20px Arial;text-align:right;padding:15px;border:2px solid #112840}.pay{border:1px solid #777;padding:12px;margin-top:15px}.muted{color:#555;font-size:11px}.actions{text-align:center;margin:15px}button{padding:12px 25px}footer{border-top:1px solid #999;margin-top:22px;padding-top:12px}@media print{body{background:white}.sheet{border:0;padding:0;margin:0;max-width:none}.actions{display:none}h2{-webkit-print-color-adjust:exact;print-color-adjust:exact}}
</style></head><body><div class="actions">Print this page or save it as PDF using your browser’s Print command.</div><article class="sheet"><header><img src="/las-logo.webp" alt="Lakes Area Security"><div><h1>LAKES AREA SECURITY</h1><p>Electronic citation / violation notice</p><p class="muted">Issuing authority is identified below.</p></div><div class="number">{{.Number}}<p style="font-size:12px">{{.Status}}</p></div></header>
<h2>1 · Issuing authority</h2><div class="grid"><div><label>Authority type</label><p>{{authority .Authority}}</p><label>Rule, client authorization or government delegation</label><p>{{.AuthorityRef}}</p></div><div><label>Issuing officer / officer ID / unit</label><p>{{.Officer}} · {{.Badge}} · {{.Unit}}</p><label>Issued</label><p>{{stamp .Issued}}</p></div></div>
<h2>2 · Person cited</h2><div class="grid"><div><label>Name</label><p>{{.Subject.Name}}</p><label>Address</label><p>{{.Subject.Address}}</p></div><div><label>Date of birth</label><p>{{.Subject.DOB}}</p><label>License / state</label><p>{{.Subject.DL}} {{.Subject.DLState}}</p></div></div>
<h2>3 · Occurrence</h2><div class="grid"><div><label>Date / time</label><p>{{stamp .Occurred}}</p><label>Location</label><p>{{.Location}}</p></div><div><label>Incident reference</label><p>{{.Incident}}</p><label>Vehicle plate / state</label><p>{{.Plate}} {{.PlateState}}</p></div></div>
<h2>4 · Violations</h2><table><thead><tr><th>Code / rule</th><th>Description</th><th>Fine</th></tr></thead><tbody>{{range .Violations}}<tr><td>{{.Code}}</td><td>{{.Description}}</td><td>{{money .AmountCents}}</td></tr>{{end}}</tbody></table><p>{{.Notes}}</p>
{{if .Fine}}<div class="total">Total assessed: {{money .AmountCents}}</div><p>Due date: {{.Due}}</p>{{else}}<div class="total">NO FINE ASSESSED</div>{{end}}
{{if eq .Status "void"}}<p>VOID · {{.VoidReason}}</p>{{end}}{{if eq .Status "paid"}}<p>PAID · {{stamp .PaidAt}}</p>{{end}}
<div class="pay"><b>Lookup, print or pay:</b> https://citations.lakesareasecurity.com<br>Citation number: <b>{{.Number}}</b><br>Access code: <b>{{.AccessCode}}</b><p class="muted">Use the citation number and access code. No payment is required for a no-fine notice. Questions or disputes should be directed to Lakes Area Security.</p></div><footer><div class="grid"><p>Issuer signature: __________________________</p><p>Recipient acknowledgement: __________________________</p></div><p class="muted">Lakes Area Security · Keep this copy for your records.</p></footer></article></body></html>`))

func formatCitationMoney(cents int64) string { return "$" + fmtCitationDollars(cents) }
func fmtCitationDollars(cents int64) string  { return fmt.Sprintf("%d.%02d", cents/100, cents%100) }
func (s *Server) printCitation(w http.ResponseWriter, c *cad.Citation) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	_ = citationPrint.Execute(w, c)
}

func citationAuthorityTitle(v string) string {
	switch v {
	case "las-property":
		return "LAS property / contract"
	case "client-authorized":
		return "Client-authorized citation"
	case "government-delegation":
		return "Government-delegated citation"
	}
	return v
}
func citationStamp(v any) string {
	var t time.Time
	switch x := v.(type) {
	case time.Time:
		t = x
	case string:
		t, _ = time.Parse(time.RFC3339, x)
	}
	if t.IsZero() {
		return "Not issued"
	}
	if zone, err := time.LoadLocation("America/Chicago"); err == nil {
		t = t.In(zone)
	}
	return t.Format("Jan 2, 2006 3:04 PM MST")
}
