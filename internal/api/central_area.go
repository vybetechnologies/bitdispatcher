package api

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

// Postal locality check only. Never treat a ZIP centroid as an incident point.
// Source: zipcodes 1.3.0, active standard ND and Clay County MN ZIPs.
//
//go:embed central_postal.json
var postalData []byte
var postalAreas = func() map[string][]string {
	var v map[string][]string
	if err := json.Unmarshal(postalData, &v); err != nil {
		panic(err)
	}
	return v
}()
var servicePattern = regexp.MustCompile(`^([0-9]{1,7}[A-Z]? [A-Z0-9 .'/#-]{2,90}), *([A-Z .'-]+),? +(ND|MN|NORTH DAKOTA|MINNESOTA),? +([0-9]{5})(-[0-9]{4})?$`)

func centralServiceAddress(address string) bool {
	m := servicePattern.FindStringSubmatch(centralAddress(address))
	if m == nil {
		return false
	}
	state := m[3]
	if state == "NORTH DAKOTA" {
		state = "ND"
	}
	if state == "MINNESOTA" {
		state = "MN"
	}
	return slices.Contains(postalAreas[state+" "+m[4]], strings.TrimSpace(m[2]))
}
