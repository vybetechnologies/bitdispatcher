package api

import (
	"github.com/biodream-llc/bitdispatcher/internal/auth"
	"github.com/biodream-llc/bitdispatcher/internal/cad"
	"net/http"
	"sort"
)

func (s *Server) citationOffenseRoutes() {
	s.handle("GET /api/citations/offenses", auth.Viewer, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		if _, ok := s.citationAgency(w, r, se, a); !ok {
			return
		}
		items := []cad.CitationOffense{}
		s.Eng.Read(func(st *cad.State) {
			for _, o := range st.CitationOffenses {
				if o.Active || se.Role == auth.Admin {
					items = append(items, *o)
				}
			}
		})
		sort.Slice(items, func(i, j int) bool {
			if items[i].Authority == items[j].Authority {
				return items[i].Code < items[j].Code
			}
			return items[i].Authority < items[j].Authority
		})
		writeJSON(w, 200, map[string]any{"items": items})
	})
	s.handle("PUT /api/admin/citation-offenses", auth.Admin, func(w http.ResponseWriter, r *http.Request, se *auth.Session, a cad.Actor) {
		var o cad.CitationOffense
		if !readJSON(w, r, &o) {
			return
		}
		saved, err := s.Eng.SaveCitationOffense(a, o)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		writeJSON(w, 200, saved)
	})
}
