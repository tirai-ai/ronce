// Package httpapi exposes the REST API transport adapter over domain
// services. Business rules live in internal/service, not here.
package httpapi

import (
	"net/http"
	"time"

	"github.com/tirai/ronce/internal/service"
)

// Server is the REST API handler.
type Server struct {
	svc     *service.Service
	mux     *http.ServeMux
	limiter *loginLimiter
	version string
}

// New builds the router with all routes and middleware.
func New(svc *service.Service, version string) *Server {
	s := &Server{
		svc:     svc,
		mux:     http.NewServeMux(),
		limiter: newLoginLimiter(10, time.Minute),
		version: version,
	}
	s.routes()
	return s
}

func (s *Server) routes() {
	// Unauthenticated endpoints.
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /readyz", s.readyz)
	s.mux.HandleFunc("GET /api/v1/version", s.versionHandler)
	s.mux.HandleFunc("GET /api/v1/auth/setup", s.setupState)
	s.mux.HandleFunc("POST /api/v1/auth/setup", s.setup)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.login)
	s.mux.HandleFunc("GET /api/v1/auth/providers", s.authProviders)
	s.mux.HandleFunc("GET /api/v1/auth/oauth/{provider}", s.oauthBegin)
	s.mux.HandleFunc("GET /api/v1/auth/oauth/{provider}/callback", s.oauthCallback)

	// Everything below requires auth.
	authed := func(pattern string, h http.HandlerFunc) {
		s.mux.Handle(pattern, s.svcAuth(http.HandlerFunc(h)))
	}

	// Session auth.
	authed("POST /api/v1/auth/logout", s.logout)
	authed("GET /api/v1/auth/me", s.me)
	authed("POST /api/v1/auth/password", s.changePassword)

	// Admin session only (handlers re-check role).
	authed("GET /api/v1/users", s.listUsers)
	authed("POST /api/v1/users", s.createUser)
	authed("PATCH /api/v1/users/{id}", s.updateUser)
	authed("POST /api/v1/users/{id}/reset-password", s.resetPassword)
	authed("GET /api/v1/api-tokens", s.listTokens)
	authed("POST /api/v1/api-tokens", s.createToken)
	authed("DELETE /api/v1/api-tokens/{id}", s.revokeToken)

	// Scratchpads.
	authed("GET /api/v1/scratchpads", s.listScratchpads)
	authed("POST /api/v1/scratchpads", s.createScratchpad)
	authed("POST /api/v1/scratchpads/validate", s.validateScratchpad)
	authed("GET /api/v1/scratchpads/{id}", s.getScratchpad)
	authed("PUT /api/v1/scratchpads/{id}/document", s.updateScratchpadDocument)
	authed("PATCH /api/v1/scratchpads/{id}/layout", s.updateScratchpadLayout)
	authed("POST /api/v1/scratchpads/{id}/archive", s.archiveScratchpad)
	authed("POST /api/v1/scratchpads/{id}/unarchive", s.unarchiveScratchpad)

	// Resources.
	authed("GET /api/v1/resources", s.listResources)
	authed("POST /api/v1/resources", s.createResource)
	authed("GET /api/v1/resources/{id}", s.getResource)
	authed("PATCH /api/v1/resources/{id}", s.updateResource)
	authed("DELETE /api/v1/resources/{id}", s.retireResource)

	// Relationships.
	authed("GET /api/v1/relationships", s.listRelationships)
	authed("POST /api/v1/relationships", s.createRelationship)
	authed("GET /api/v1/relationships/{id}", s.getRelationship)
	authed("PATCH /api/v1/relationships/{id}", s.updateRelationship)
	authed("DELETE /api/v1/relationships/{id}", s.deleteRelationship)

	// Analysis.
	authed("GET /api/v1/resources/{id}/neighbors", s.neighbors)
	authed("GET /api/v1/resources/{id}/dependencies", s.dependencies)
	authed("GET /api/v1/resources/{id}/dependents", s.dependents)
	authed("GET /api/v1/resources/{id}/blast-radius", s.blastRadius)
	authed("GET /api/v1/topology", s.topology)
	authed("GET /api/v1/dashboard", s.dashboard)
	authed("GET /api/v1/gaps", s.gaps)
	authed("POST /api/v1/resources/{id}/gaps/{issue}/ignore", s.ignoreGap)
	authed("DELETE /api/v1/resources/{id}/gaps/{issue}/ignore", s.restoreGap)

	// Audit.
	authed("GET /api/v1/audit-events", s.auditEvents)

	// Kinds.
	authed("GET /api/v1/resource-kinds", s.listResourceKinds)
	authed("GET /api/v1/relationship-kinds", s.listRelationshipKinds)
	authed("GET /api/v1/edge-rules", s.edgeRules)

	// Import/export.
	authed("GET /api/v1/export", s.exportGraph)
	authed("POST /api/v1/import/validate", s.importValidate)
	authed("POST /api/v1/import", s.importGraph)
}

func (s *Server) svcAuth(next http.Handler) http.Handler {
	a := &authn{svc: s.svc}
	return a.wrap(next)
}

// Handler returns the fully-middlewared handler.
func (s *Server) Handler() http.Handler {
	var h http.Handler = s.mux
	h = withRecover(h)
	h = withSecurityHeaders(h)
	h = withLogging(h)
	h = withRequestID(h)
	return h
}
