// Apply the approved LAS service area and 2026 property schedule to a stopped installation.
package main

import (
	"fmt"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"os"
	"path/filepath"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}
func main() {
	if len(os.Args) != 2 {
		panic("usage: las-region DATA_DIRECTORY")
	}
	path := filepath.Join(os.Args[1], "ledger.jsonl")
	info, err := os.Stat(path)
	must(err)
	if info.Size() == 0 {
		panic("empty ledger")
	}
	eng, err := cad.Open(path)
	must(err)
	defer eng.Close()
	var settings cad.Settings
	var missing []cad.CitationOffense
	eng.Read(func(st *cad.State) {
		settings = st.Settings
		if settings.Agency != "Lakes Area Security" {
			panic("wrong agency")
		}
		for _, authority := range []string{"las-property", "client-authorized"} {
			for _, v := range []struct {
				code, description string
				cents             int64
			}{
				{"PK01", "Parking outside marked spaces", 2500},
				{"PK02", "Parking without a required permit", 2500},
				{"PK03", "Unauthorized parking in a reserved space", 5000},
				{"PK04", "Blocking access", 7500},
				{"PR01", "Unauthorized dumping", 10000},
				{"WN01", "Noise violation (warning)", 0},
				{"WN02", "Smoking in a prohibited area (warning)", 0},
			} {
				o := cad.CitationOffense{Code: v.code, Description: v.description, Authority: authority, AmountCents: v.cents, Active: true}
				if old := st.CitationOffenses[authority+":"+v.code]; old != nil {
					o.Version = old.Version
					if *old != o {
						panic("existing offense differs: " + authority + ":" + v.code)
					}
				} else {
					missing = append(missing, o)
				}
			}
		}
	})
	defaults := cad.LASSettings()
	settings.MapCenter, settings.MapZoom = defaults.MapCenter, defaults.MapZoom
	settings.MapTiles, settings.MapAttribution = defaults.MapTiles, defaults.MapAttribution
	actor := cad.Actor{User: "las-configuration", Role: "admin", Duty: "admin"}
	must(eng.SaveSettings(actor, settings))
	for _, o := range missing {
		_, err := eng.SaveCitationOffense(actor, o)
		must(err)
	}
	eng.Read(func(st *cad.State) {
		fmt.Println("center", st.Settings.MapCenter, "zoom", st.Settings.MapZoom, "provider", st.Settings.MapAttribution, "records", len(st.LASRecords))
		counts := map[string]int{}
		for _, o := range st.CitationOffenses {
			if o.Active {
				counts[o.Authority]++
			}
		}
		fmt.Println("active offenses", counts)
	})
}
