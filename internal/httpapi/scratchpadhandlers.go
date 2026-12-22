package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
)

type scratchpadDocumentPayload struct {
	Document json.RawMessage `json:"document"`
}

func (s *Server) listScratchpads(w http.ResponseWriter, r *http.Request) {
	f := sqlite.ScratchpadFilter{
		Query:           r.URL.Query().Get("q"),
		IncludeArchived: r.URL.Query().Get("include_archived") == "true",
		Cursor:          r.URL.Query().Get("cursor"),
		Limit:           queryInt(r, "limit", 100),
	}
	page, err := s.svc.ListScratchpads(r.Context(), Actor(r.Context()), f)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"data": page.Data, "next_cursor": page.NextCursor, "has_more": page.HasMore,
	})
}

func (s *Server) validateScratchpad(w http.ResponseWriter, r *http.Request) {
	var in scratchpadDocumentPayload
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	report, err := s.svc.ValidateScratchpad(r.Context(), Actor(r.Context()), in.Document)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": report})
}

func (s *Server) createScratchpad(w http.ResponseWriter, r *http.Request) {
	var in scratchpadDocumentPayload
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	status, body, err := s.svc.CreateScratchpad(r.Context(), Actor(r.Context()),
		RequestID(r.Context()), in.Document, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (s *Server) getScratchpad(w http.ResponseWriter, r *http.Request) {
	sp, err := s.svc.GetScratchpad(r.Context(), Actor(r.Context()), r.PathValue("id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": sp})
}

func (s *Server) updateScratchpadDocument(w http.ResponseWriter, r *http.Request) {
	ver, err := ifMatch(r)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var in scratchpadDocumentPayload
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	sp, err := s.svc.UpdateScratchpadDocument(r.Context(), Actor(r.Context()),
		RequestID(r.Context()), r.PathValue("id"), in.Document, ver)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": sp})
}

func (s *Server) updateScratchpadLayout(w http.ResponseWriter, r *http.Request) {
	var in service.ScratchpadLayoutInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	res, err := s.svc.UpdateScratchpadLayout(r.Context(), Actor(r.Context()),
		RequestID(r.Context()), r.PathValue("id"), in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) archiveScratchpad(w http.ResponseWriter, r *http.Request) {
	s.setScratchpadArchiveState(w, r, true)
}

func (s *Server) unarchiveScratchpad(w http.ResponseWriter, r *http.Request) {
	s.setScratchpadArchiveState(w, r, false)
}

func (s *Server) setScratchpadArchiveState(w http.ResponseWriter, r *http.Request, archived bool) {
	ver, err := ifMatch(r)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var sp any
	if archived {
		sp, err = s.svc.ArchiveScratchpad(r.Context(), Actor(r.Context()), RequestID(r.Context()), r.PathValue("id"), ver)
	} else {
		sp, err = s.svc.UnarchiveScratchpad(r.Context(), Actor(r.Context()), RequestID(r.Context()), r.PathValue("id"), ver)
	}
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": sp})
}
