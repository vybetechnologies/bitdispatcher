package cad

import (
	"strings"
	"time"
)

// CentralPhoneID resolves only the provider key that originally created this call.
func (s *State) CentralPhoneID(number string, now time.Time) string {
	const prefix = "Central|central-phone-"
	if number == "" {
		return ""
	}
	for key, v := range s.clientCommands {
		if v.Type == EvIncCreated && v.Number == number && strings.HasPrefix(key, prefix) && !v.At.After(now) && now.Sub(v.At) < 90*24*time.Hour {
			return strings.TrimPrefix(key, prefix)
		}
	}
	return ""
}
