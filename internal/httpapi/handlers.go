package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
)

// ---- meta ----

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.DB().Ping(r.Context()); err != nil {
		writeJSON(w, 503, map[string]string{"status": "not_ready"})
		return
	}
	v, err := s.svc.DB().MigrationVersion(r.Context())
	if err != nil || v == 0 {
		writeJSON(w, 503, map[string]string{"status": "migrating"})
		return
	}
	writeJSON(w, 200, map[string]any{"status": "ready", "schema_version": v})
}

func (s *Server) versionHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]string{"version": s.version, "api": "v1"})
}

// ---- resources ----

func (s *Server) listResources(w http.ResponseWriter, r *http.Request) {
	actor := Actor(r.Context())
	f := sqlite.ResourceFilter{
		Kind:        r.URL.Query().Get("kind"),
		Environment: r.URL.Query().Get("environment"),
		Status:      r.URL.Query().Get("status"),
		Owner:       r.URL.Query().Get("owner"),
		Tag:         r.URL.Query().Get("tag"),
		Layer:       r.URL.Query().Get("layer"),
		Query:       r.URL.Query().Get("q"),
		Cursor:      r.URL.Query().Get("cursor"),
		Limit:       queryInt(r, "limit", 100),
	}
	if r.URL.Query().Get("attention") == "true" {
		gaps, err := s.svc.DocumentationGaps(r.Context(), actor, 90, 5000)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		f.IDs = make([]string, len(gaps))
		for i, g := range gaps {
			f.IDs[i] = g.Resource.ID
		}
	}
	page, err := s.svc.ListResources(r.Context(), actor, f)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"data": page.Data, "next_cursor": page.NextCursor, "has_more": page.HasMore,
	})
}

func (s *Server) createResource(w http.ResponseWriter, r *http.Request) {
	actor := Actor(r.Context())
	var in service.ResourceInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	status, body, err := s.svc.CreateResource(r.Context(), actor,
		RequestID(r.Context()), in, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (s *Server) getResource(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.GetResource(r.Context(), Actor(r.Context()), r.PathValue("id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) updateResource(w http.ResponseWriter, r *http.Request) {
	actor := Actor(r.Context())
	ver, err := ifMatch(r)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var in service.ResourceInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	res, err := s.svc.UpdateResource(r.Context(), actor,
		RequestID(r.Context()), r.PathValue("id"), in, ver)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) retireResource(w http.ResponseWriter, r *http.Request) {
	ver, err := ifMatch(r)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	err = s.svc.RetireResource(r.Context(), Actor(r.Context()),
		RequestID(r.Context()), r.PathValue("id"), ver)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]string{"status": "retired"}})
}

// ---- relationships ----

func (s *Server) listRelationships(w http.ResponseWriter, r *http.Request) {
	actor := Actor(r.Context())
	f := sqlite.RelationshipFilter{
		ResourceID: r.URL.Query().Get("resource_id"),
		SourceID:   r.URL.Query().Get("source_id"),
		TargetID:   r.URL.Query().Get("target_id"),
		Kind:       r.URL.Query().Get("kind"),
		Cursor:     r.URL.Query().Get("cursor"),
		Limit:      queryInt(r, "limit", 100),
	}
	page, err := s.svc.ListRelationships(r.Context(), actor, f)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"data": page.Data, "next_cursor": page.NextCursor, "has_more": page.HasMore,
	})
}

func (s *Server) createRelationship(w http.ResponseWriter, r *http.Request) {
	actor := Actor(r.Context())
	var in service.RelationshipInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	rel, err := s.svc.CreateRelationship(r.Context(), actor, RequestID(r.Context()), in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 201, map[string]any{"data": rel})
}

func (s *Server) getRelationship(w http.ResponseWriter, r *http.Request) {
	rel, err := s.svc.GetRelationship(r.Context(), Actor(r.Context()), r.PathValue("id"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": rel})
}

func (s *Server) updateRelationship(w http.ResponseWriter, r *http.Request) {
	actor := Actor(r.Context())
	ver, err := ifMatch(r)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	var in service.RelationshipInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	rel, err := s.svc.UpdateRelationship(r.Context(), actor,
		RequestID(r.Context()), r.PathValue("id"), in, ver)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": rel})
}

func (s *Server) deleteRelationship(w http.ResponseWriter, r *http.Request) {
	ver, err := ifMatch(r)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	err = s.svc.DeleteRelationship(r.Context(), Actor(r.Context()),
		RequestID(r.Context()), r.PathValue("id"), ver)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]string{"status": "deleted"}})
}

// ---- analysis ----

func (s *Server) neighbors(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.Neighbors(r.Context(), Actor(r.Context()),
		r.PathValue("id"), queryInt(r, "limit", 500))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) dependencies(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.Dependencies(r.Context(), Actor(r.Context()),
		r.PathValue("id"), commaList(r, "kinds"),
		queryInt(r, "depth", 2), queryInt(r, "limit", 1000))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) dependents(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.Dependents(r.Context(), Actor(r.Context()),
		r.PathValue("id"), commaList(r, "kinds"),
		queryInt(r, "depth", 2), queryInt(r, "limit", 1000))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) blastRadius(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.BlastRadius(r.Context(), Actor(r.Context()),
		r.PathValue("id"), r.URL.Query().Get("include_contains") == "true",
		queryInt(r, "depth", 5), queryInt(r, "limit", 1000))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) topology(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.Topology(r.Context(), Actor(r.Context()),
		r.URL.Query().Get("root"), commaList(r, "kinds"),
		queryInt(r, "depth", 2), queryInt(r, "limit", 500))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.Dashboard(r.Context(), Actor(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) gaps(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.ListDocumentationGaps(r.Context(), Actor(r.Context()),
		queryInt(r, "stale_days", 90), queryInt(r, "limit", 5000), r.URL.Query().Get("include_ignored") == "true")
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) ignoreGap(w http.ResponseWriter, r *http.Request) {
	var in service.GapIgnoreInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeErr(w, r, err)
		return
	}
	res, err := s.svc.IgnoreGap(r.Context(), Actor(r.Context()), RequestID(r.Context()), r.PathValue("id"), r.PathValue("issue"), in)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": res})
}

func (s *Server) restoreGap(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.RestoreGap(r.Context(), Actor(r.Context()), RequestID(r.Context()), r.PathValue("id"), r.PathValue("issue")); err != nil {
		writeErr(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- audit ----

func (s *Server) auditEvents(w http.ResponseWriter, r *http.Request) {
	f := sqlite.AuditFilter{
		EntityType: r.URL.Query().Get("entity_type"),
		EntityID:   r.URL.Query().Get("entity_id"),
		ActorID:    r.URL.Query().Get("actor_id"),
		Action:     r.URL.Query().Get("action"),
		Since:      r.URL.Query().Get("since"),
		Until:      r.URL.Query().Get("until"),
		Cursor:     r.URL.Query().Get("cursor"),
		Limit:      queryInt(r, "limit", 100),
	}
	page, err := s.svc.ListAuditEvents(r.Context(), Actor(r.Context()), f)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"data": page.Data, "next_cursor": page.NextCursor, "has_more": page.HasMore,
	})
}

// ---- kinds ----

func (s *Server) listResourceKinds(w http.ResponseWriter, r *http.Request) {
	kinds, err := s.svc.ListResourceKinds(r.Context(), Actor(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": kinds})
}

func (s *Server) listRelationshipKinds(w http.ResponseWriter, r *http.Request) {
	kinds, err := s.svc.ListRelationshipKinds(r.Context(), Actor(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": kinds})
}

// edgeRules serves the static edge-constraint matrix: for each relationship
// kind, which source kinds may point at which target kinds. Relationship
// kinds absent from the matrix are unconstrained.
func (s *Server) edgeRules(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"data": domain.EdgeRules})
}

// ---- import/export ----

func (s *Server) exportGraph(w http.ResponseWriter, r *http.Request) {
	graph, err := s.svc.ExportGraph(r.Context(), Actor(r.Context()))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, graph)
}

func (s *Server) importValidate(w http.ResponseWriter, r *http.Request) {
	var doc service.GraphDocument
	r.Body = http.MaxBytesReader(w, r.Body, maxBody*4)
	if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
		writeErr(w, r, domain.Errf(400, "bad_json", "invalid document: %v", err))
		return
	}
	report, err := s.svc.ValidateImport(r.Context(), Actor(r.Context()), &doc)
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": report})
}

func (s *Server) importGraph(w http.ResponseWriter, r *http.Request) {
	var doc service.GraphDocument
	r.Body = http.MaxBytesReader(w, r.Body, maxBody*4)
	if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
		writeErr(w, r, domain.Errf(400, "bad_json", "invalid document: %v", err))
		return
	}
	report, err := s.svc.ImportGraph(r.Context(), Actor(r.Context()),
		RequestID(r.Context()), &doc,
		r.URL.Query().Get("conflict") == "skip",
		r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeErr(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"data": report})
}
