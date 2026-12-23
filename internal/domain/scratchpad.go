package domain

import (
	"encoding/json"
	"time"
)

// Scratchpad is the persisted envelope for an agent-authored visual
// architecture document. The document column is canonical JSON; pins inside
// it are server-owned layout state merged across full-document updates.
type Scratchpad struct {
	ID                 string          `json:"id"`
	Title              string          `json:"title"`
	Document           json.RawMessage `json:"document"`
	Source             string          `json:"source"`
	CreatedByActorID   string          `json:"created_by_actor_id"`
	CreatedByActorType string          `json:"created_by_actor_type"`
	CreatedByActorName string          `json:"created_by_actor_name"`
	Version            int             `json:"version"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
	ArchivedAt         *time.Time      `json:"archived_at,omitempty"`
}

// ScratchpadSummary is the list representation. The potentially large
// canonical document is deliberately omitted from list responses.
type ScratchpadSummary struct {
	ID                 string     `json:"id"`
	Title              string     `json:"title"`
	Source             string     `json:"source"`
	CreatedByActorID   string     `json:"created_by_actor_id"`
	CreatedByActorType string     `json:"created_by_actor_type"`
	CreatedByActorName string     `json:"created_by_actor_name"`
	Version            int        `json:"version"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
	ArchivedAt         *time.Time `json:"archived_at,omitempty"`
}

// ScratchpadDocument is schema version 1 of the canonical visual document.
// It is deliberately independent from inventory resources and relationships.
type ScratchpadDocument struct {
	SchemaVersion int                    `json:"schema_version"`
	Meta          ScratchpadMeta         `json:"meta"`
	Zones         []ScratchpadZone       `json:"zones,omitempty"`
	Nodes         []ScratchpadNode       `json:"nodes"`
	Edges         []ScratchpadEdge       `json:"edges,omitempty"`
	Annotations   []ScratchpadAnnotation `json:"annotations,omitempty"`
	Panels        []ScratchpadPanel      `json:"panels,omitempty"`
	Legend        *ScratchpadLegend      `json:"legend,omitempty"`
	Layout        *ScratchpadLayout      `json:"layout,omitempty"`
}

type ScratchpadMeta struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Footer   string `json:"footer,omitempty"`
}

type ScratchpadZone struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Tone        string `json:"tone,omitempty"`
	Style       string `json:"style,omitempty"`
}

type ScratchpadTextLine struct {
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"`
}

type ScratchpadPlacement struct {
	Region string `json:"region,omitempty"`
	Order  *int   `json:"order,omitempty"`
}

type ScratchpadNode struct {
	ID        string               `json:"id"`
	Type      string               `json:"type"`
	Title     string               `json:"title"`
	Subtitle  string               `json:"subtitle,omitempty"`
	Zone      string               `json:"zone,omitempty"`
	Tone      string               `json:"tone,omitempty"`
	Details   []ScratchpadTextLine `json:"details,omitempty"`
	Placement *ScratchpadPlacement `json:"placement,omitempty"`
}

type ScratchpadEdge struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	Target    string `json:"target"`
	Type      string `json:"type"`
	Label     string `json:"label,omitempty"`
	Sublabel  string `json:"sublabel,omitempty"`
	Protocol  string `json:"protocol,omitempty"`
	Transport string `json:"transport,omitempty"`
	Port      *int   `json:"port,omitempty"`
	Tone      string `json:"tone,omitempty"`
	Dashed    bool   `json:"dashed,omitempty"`
	Direction string `json:"direction,omitempty"`
}

type ScratchpadAnnotation struct {
	ID        string               `json:"id"`
	Type      string               `json:"type"`
	Title     string               `json:"title,omitempty"`
	Body      string               `json:"body"`
	Zone      string               `json:"zone,omitempty"`
	Tone      string               `json:"tone,omitempty"`
	Placement *ScratchpadPlacement `json:"placement,omitempty"`
}

type ScratchpadPanel struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Tone    string   `json:"tone,omitempty"`
	Bullets []string `json:"bullets"`
}

type ScratchpadLegend struct {
	Mode  string                 `json:"mode"`
	Items []ScratchpadLegendItem `json:"items,omitempty"`
}

type ScratchpadLegendItem struct {
	Label  string `json:"label"`
	Symbol string `json:"symbol,omitempty"`
	Tone   string `json:"tone,omitempty"`
}

type ScratchpadLayout struct {
	Mode string                   `json:"mode"`
	Pins map[string]ScratchpadPin `json:"pins,omitempty"`
}

type ScratchpadPin struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

const (
	ScratchpadNodeActor    = "actor"
	ScratchpadNodeProcess  = "process"
	ScratchpadNodeService  = "service"
	ScratchpadNodeDatabase = "database"
	ScratchpadNodeState    = "state"
	ScratchpadNodeArtifact = "artifact"
	ScratchpadNodeExternal = "external"
	ScratchpadNodeNote     = "note"
)

const (
	ScratchpadEdgeRequest    = "request"
	ScratchpadEdgeDependency = "dependency"
	ScratchpadEdgeData       = "data"
	ScratchpadEdgeFilesystem = "filesystem"
	ScratchpadEdgeControl    = "control"
	ScratchpadEdgeReference  = "reference"
)

const (
	ScratchpadZoneHost          = "host"
	ScratchpadZoneNetwork       = "network"
	ScratchpadZoneTrustBoundary = "trust_boundary"
	ScratchpadZoneGroup         = "group"
)

const (
	ScratchpadAnnotationNote       = "note"
	ScratchpadAnnotationWarning    = "warning"
	ScratchpadAnnotationDecision   = "decision"
	ScratchpadAnnotationAssumption = "assumption"
	ScratchpadAnnotationRisk       = "risk"
)
