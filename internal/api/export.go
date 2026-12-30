package api

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"

	"computemesh/internal/store"
)

// export gives a company, or a person with an account of their own, a copy of
// what ComputeMesh holds about them. Secrets are left out. It is a POST so that
// the activity log shows who took a copy.
func (s *Server) export(w http.ResponseWriter, r *http.Request, u store.User) {
	if u.ID == nil || u.Company && !u.CompanyAdmin || u.KeyRole != "" && u.KeyRole != "admin" {
		http.Error(w, "only a company admin can download the company's data", http.StatusForbidden)
		return
	}
	head := map[string]any{"format": "computemesh-export/1", "exported_at": time.Now().UTC().Format(time.RFC3339),
		"money": "millionths of a euro", "left_out": "passwords, keys, tokens, webhook addresses, job variables, job logs and job files"}
	if u.Company && s.Directory != nil {
		members, err := s.Directory.Members(r.Context(), u.Account)
		if err != nil {
			s.directoryFail(w, err)
			return
		}
		head["members"] = members
	}
	start, err := json.Marshal(head)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="computemesh-export.json"`)
	w.Header().Set("Cache-Control", "no-store")
	if _, err = w.Write(start[:len(start)-1]); err == nil {
		if err = s.Sched.Export(r.Context(), *u.ID, u.Account, w); err == nil {
			_, err = io.WriteString(w, "\n}\n")
		}
	}
	if err != nil {
		// Part of the file is sent already: break off, so nobody takes it for complete.
		log.Print("export: ", err)
		panic(http.ErrAbortHandler)
	}
}
