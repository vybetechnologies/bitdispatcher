package api

import (
	"net/http"
	"testing"
	"time"
)

func TestCentralAudioBoundary(t *testing.T) {
	id := "test-id"
	good := "wss://phone-call-websocket.vapi-prod-3-backend-1.vapi.ai/test-id/listen"
	if !validListenURL(good, id) {
		t.Fatal("valid endpoint")
	}
	for _, u := range []string{"wss://vapi.ai.example.org/test-id/listen", "wss://a.vapi.ai/other/listen", "wss://a.vapi.ai/test-id/control", "ws://a.vapi.ai/test-id/listen", "wss://user@a.vapi.ai/test-id/listen"} {
		if validListenURL(u, id) {
			t.Fatal(u)
		}
	}
	d := centralDesk{}
	now := time.Now()
	d.bindPhone("A", id, good, now)
	d.bindPhone("A", "other", "", now)
	if d.phoneAudio["A"].ID != id {
		t.Fatal("call changed")
	}
	d.bindPhone("B", "other", "", now.Add(time.Hour))
	if _, ok := d.phoneAudio["A"]; ok {
		t.Fatal("expired binding")
	}
	v := recordingInfo{ID: id, Type: "inboundPhoneCall", PhoneNumberID: "line", Status: "ended"}
	if v.location(id, "line") == "" || v.location(id, "wrong") != "" || v.location("other", "line") != "" {
		t.Fatal("recording scope")
	}
	v.Type = "outboundPhoneCall"
	if v.location(id, "line") != "" {
		t.Fatal("outbound")
	}
	v.Type = "inboundPhoneCall"
	v.Status = "in-progress"
	if v.location(id, "line") != "" {
		t.Fatal("still live")
	}
	f := listenFormat{"start", "linear16", "raw", 16000, 2}
	if !f.valid() {
		t.Fatal(f)
	}
	f.Channels = 3
	if f.valid() {
		t.Fatal(f)
	}
}

func TestCentralRedirect(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://bucket.s3.amazonaws.com/clip", nil)
	req.Header.Set("Authorization", "Bearer test")
	if audioRedirect(req, []*http.Request{req}) != nil || req.Header.Get("Authorization") != "" {
		t.Fatal("credential on download")
	}
	req.URL.Host = "localhost"
	if audioRedirect(req, []*http.Request{req}) == nil {
		t.Fatal("redirect")
	}
}
