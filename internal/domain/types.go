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
	ScopeRead            = "read"
	ScopeWrite           = "write"
	ScopeRetire          = "retire"
	ScopeAudit           = "audit"
	ScopeScratchpadRead  = "scratchpad_read"
	ScopeScratchpadWrite = "scratchpad_write"
)

// Permission is a fine-grained capability checked by Actor.Can.
// Services require permissions, never roles or scopes directly, so the
// policy lives in exactly one place: rolePermissions/scopePermissions.
type Permission string

const (
	PermGraphRead       Permission = "graph:read"
	PermGraphWrite      Permission = "graph:write"
	PermGraphRetire     Permission = "graph:retire"
	PermAuditRead       Permission = "audit:read"
	PermUsersManage     Permission = "users:manage"
	PermTokensManage    Permission = "tokens:manage"
	PermScratchpadRead  Permission = "scratchpad:read"
	PermScratchpadWrite Permission = "scratchpad:write"
)

// rolePermissions is the static role → permission matrix.
var rolePermissions = map[string][]Permission{
	RoleAdmin:  {PermGraphRead, PermGraphWrite, PermGraphRetire, PermAuditRead, PermUsersManage, PermTokensManage, PermScratchpadRead, PermScratchpadWrite},
	RoleEditor: {PermGraphRead, PermGraphWrite, PermGraphRetire, PermScratchpadRead, PermScratchpadWrite},
	RoleViewer: {PermGraphRead, PermScratchpadRead},
}

// scopePermissions is the token scope → permission matrix. Scopes map
// 1:1 to permissions: write does not imply read.
var scopePermissions = map[string][]Permission{
	ScopeRead:            {PermGraphRead},
	ScopeWrite:           {PermGraphWrite},
	ScopeRetire:          {PermGraphRetire},
	ScopeAudit:           {PermAuditRead},
	ScopeScratchpadRead:  {PermScratchpadRead},
	ScopeScratchpadWrite: {PermScratchpadWrite},
}

// Actor identifies who performed an action: a browser user, an API
// token, or the system itself.
type Actor struct {
	Type   string   `json:"type"` // "user", "token", "system"
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Role   string   `json:"role,omitempty"`   // user role; empty for tokens
	Scopes []string `json:"scopes,omitempty"` // token scopes; empty for users
}

// Permissions returns the actor's effective permission set: the role
// matrix for users, the union of scope permissions for tokens.
func (a Actor) Permissions() []Permission {
	seen := map[Permission]bool{}
	var out []Permission
	add := func(perms []Permission) {
		for _, p := range perms {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	switch a.Type {
	case "user":
		add(rolePermissions[a.Role])
	case "token":
		for _, s := range a.Scopes {
			add(scopePermissions[s])
		}
	}
	return out
}

// Can reports whether the actor holds a permission. System actors are
// always authorized.
func (a Actor) Can(p Permission) bool {
	if a.Type == "system" {
		return true
	}
	for _, held := range a.Permissions() {
		if held == p {
			return true
		}
	}
	return false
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
	Email     string    `json:"email,omitempty"`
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
