// Package domain holds Ronce's core types, shared by every transport
// (REST, MCP, CLI). Transports are adapters; all invariants live here
// and in internal/service.
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Resource lifecycle statuses.
const (
	StatusPlanned = "planned"
	StatusActive  = "active"
	StatusRetired = "retired"
	StatusUnknown = "unknown"
)

// Resource provenance sources.
const (
	SourceManual = "manual"
	SourceAgent  = "agent"
	SourceImport = "import"
)

// Built-in relationship kinds.
const (
	RelContains     = "contains"
	RelHosts        = "hosts"
	RelDependsOn    = "depends_on"
	RelConnectsTo   = "connects_to"
	RelBacksUpTo    = "backs_up_to"
	RelReplicatesTo = "replicates_to"
	RelRoutesTo     = "routes_to"
)

// Roles for browser-authenticated users.
const (
	RoleAdmin  = "admin"
	RoleEditor = "editor"
	RoleViewer = "viewer"
)

// API token scopes.
const (
	ScopeRead   = "read"
	ScopeWrite  = "write"
	ScopeRetire = "retire"
	ScopeAudit  = "audit"
)

// Actor identifies who performed an action: a browser user, an API
// token, or the system itself.
type Actor struct {
	Type   string   `json:"type"` // "user", "token", "system"
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Role   string   `json:"role,omitempty"`   // user role; empty for tokens
	Scopes []string `json:"scopes,omitempty"` // token scopes; empty for users
}

// HasScope reports whether a token actor holds a scope. User actors are
// authorized by role elsewhere; system always passes.
func (a Actor) HasScope(s string) bool {
	if a.Type == "system" {
		return true
	}
	if a.Type == "user" {
		return true // users are authorized by role, not scopes
	}
	for _, sc := range a.Scopes {
		if sc == s {
			return true
		}
	}
	return false
}

// CanMutate reports whether the actor may create/update graph data.
func (a Actor) CanMutate() bool {
	if a.Type == "user" {
		return a.Role == RoleAdmin || a.Role == RoleEditor
	}
	return a.HasScope(ScopeWrite)
}

// CanRetire reports whether the actor may retire resources or remove edges.
func (a Actor) CanRetire() bool {
	if a.Type == "user" {
		return a.Role == RoleAdmin || a.Role == RoleEditor
	}
	return a.HasScope(ScopeRetire)
}

// CanAudit reports whether the actor may read the audit log.
func (a Actor) CanAudit() bool {
	if a.Type == "user" {
		return a.Role == RoleAdmin
	}
	return a.HasScope(ScopeAudit)
}

type Resource struct {
	ID          string          `json:"id"`
	Kind        string          `json:"kind"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Environment string          `json:"environment"`
	Status      string          `json:"status"`
	Owner       string          `json:"owner"`
	Criticality string          `json:"criticality"`
	Tags        []string        `json:"tags"`
	Properties  json.RawMessage `json:"properties"`
	Source      string          `json:"source"`
	VerifiedAt  *time.Time      `json:"verified_at"`
	Version     int             `json:"version"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

type Relationship struct {
	ID         string          `json:"id"`
	SourceID   string          `json:"source_id"`
	TargetID   string          `json:"target_id"`
	Kind       string          `json:"kind"`
	Properties json.RawMessage `json:"properties"`
	Source     string          `json:"source"`
	Version    int             `json:"version"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

type Kind struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	BuiltIn     bool   `json:"built_in"`
	// OSILayer is the resource kind's band in stratified topology views:
	// infra | L3 | L4 | L7. Empty on relationship kinds.
	OSILayer  string    `json:"osi_layer,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// OSI layer bands for resource kinds.
const (
	LayerInfra = "infra"
	LayerL3    = "L3"
	LayerL4    = "L4"
	LayerL7    = "L7"
)

// ValidOSILayer reports whether s is a usable layer value (empty means
// the caller left it unset — treat as LayerInfra).
func ValidOSILayer(s string) bool {
	switch s {
	case "", LayerInfra, LayerL3, LayerL4, LayerL7:
		return true
	}
	return false
}

type User struct {
	ID        string    `json:"id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	Active    bool      `json:"active"`
	MustReset bool      `json:"must_reset_password"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	TokenHash  string     `json:"-"` // never serialized
	Scopes     []string   `json:"scopes"`
	CreatedBy  string     `json:"created_by"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

type AuditEvent struct {
	ID         string          `json:"id"`
	ActorID    string          `json:"actor_id"`
	ActorType  string          `json:"actor_type"`
	ActorName  string          `json:"actor_name"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	RequestID  string          `json:"request_id"`
	Before     json.RawMessage `json:"before,omitempty"`
	After      json.RawMessage `json:"after,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
}

// ---- Validation ----

var (
	kindNameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
	usernameRE = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,64}$`)
)

func ValidStatus(s string) bool {
	switch s {
	case StatusPlanned, StatusActive, StatusRetired, StatusUnknown:
		return true
	}
	return false
}

func ValidKindName(s string) bool { return kindNameRE.MatchString(s) }

func ValidUsername(s string) bool { return usernameRE.MatchString(s) }

// ---- Errors ----

// Err is the domain error type. Code maps to an HTTP status via
// StatusCode; Details carries machine-readable context.
type Err struct {
	StatusCode int    `json:"-"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	Details    any    `json:"details,omitempty"`
}

func (e *Err) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

func NewErr(status int, code, msg string) *Err {
	return &Err{StatusCode: status, Code: code, Message: msg}
}

func Errf(status int, code, format string, args ...any) *Err {
	return &Err{StatusCode: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

var (
	ErrNotFound        = errors.New("not found")
	ErrVersionConflict = errors.New("version conflict")
)

// AsErr converts arbitrary errors to *Err, mapping store sentinel errors.
func AsErr(err error) *Err {
	var de *Err
	if errors.As(err, &de) {
		return de
	}
	switch {
	case errors.Is(err, ErrNotFound):
		return NewErr(404, "not_found", "resource not found")
	case errors.Is(err, ErrVersionConflict):
		return NewErr(412, "version_conflict", "the resource was modified by another request")
	default:
		return NewErr(500, "internal_error", "internal error")
	}
}
