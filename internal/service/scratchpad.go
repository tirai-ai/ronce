package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/store/sqlite"
)

const (
	maxScratchpadDocumentBytes = 192 << 10 // 192 KiB; audit stores before/after copies
	maxScratchpadNodes         = 100
	maxScratchpadEdges         = 150
	maxScratchpadZones         = 20
	maxScratchpadAnnotations   = 20
	maxScratchpadPanels        = 8
	maxScratchpadPanelBullets  = 12
	maxScratchpadNodeDetails   = 12
	maxScratchpadLegendItems   = 24
	maxScratchpadValidationErr = 100
	maxScratchpadCoordinate    = 100000
)

var scratchpadIDRE = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

var scratchpadSecretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`),
	regexp.MustCompile(`(?i)\b(password|passwd|api[_-]?key|client_secret|access_token)\s*[:=]\s*["']?[^\s"']{4,}`),
}

// ScratchpadValidationReport is returned by the non-mutating validation
// endpoint/tool so agents can fix a document before create or update.
type ScratchpadValidationReport struct {
	Valid  bool                     `json:"valid"`
	Errors []string                 `json:"errors"`
	Counts ScratchpadDocumentCounts `json:"counts"`
}

type ScratchpadDocumentCounts struct {
	Nodes       int `json:"nodes"`
	Edges       int `json:"edges"`
	Zones       int `json:"zones"`
	Annotations int `json:"annotations"`
	Panels      int `json:"panels"`
}

// ScratchpadLayoutInput is the human layout-autosave write shape. Replace
// makes Pins the complete desired pin set; otherwise Pins and Unpin are
// merged into the current set. BaseVersion is diagnostic only: the server
// intentionally merges against the latest document so a layout autosave does
// not destroy a concurrent agent document update.
type ScratchpadLayoutInput struct {
	BaseVersion int                             `json:"base_version"`
	Pins        map[string]domain.ScratchpadPin `json:"pins"`
	Unpin       []string                        `json:"unpin"`
	Replace     bool                            `json:"replace"`
}

type ScratchpadLayoutResult struct {
	Scratchpad       *domain.Scratchpad `json:"scratchpad"`
	DroppedPins      []string           `json:"dropped_pins,omitempty"`
	StaleBaseVersion bool               `json:"stale_base_version,omitempty"`
}

func scratchpadCounts(doc *domain.ScratchpadDocument) ScratchpadDocumentCounts {
	return ScratchpadDocumentCounts{
		Nodes: len(doc.Nodes), Edges: len(doc.Edges), Zones: len(doc.Zones),
		Annotations: len(doc.Annotations), Panels: len(doc.Panels),
	}
}

func appendValidationErr(errs []string, format string, args ...any) []string {
	if len(errs) >= maxScratchpadValidationErr {
		return errs
	}
	return append(errs, fmt.Sprintf(format, args...))
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

func validText(s string) bool {
	for _, r := range s {
		if r < 0x20 && r != '\n' && r != '\t' {
			return false
		}
		if r == 0x7f {
			return false
		}
	}
	return true
}

func checkString(errs []string, path, s string, required bool, maxLen int) []string {
	if s == "" {
		if required {
			errs = appendValidationErr(errs, "%s is required", path)
		}
		return errs
	}
	if required && strings.TrimSpace(s) == "" {
		return appendValidationErr(errs, "%s is required", path)
	}
	if runeLen(s) > maxLen {
		errs = appendValidationErr(errs, "%s exceeds %d characters", path, maxLen)
	}
	if !validText(s) {
		errs = appendValidationErr(errs, "%s contains unsupported control characters", path)
	}
	for _, re := range scratchpadSecretPatterns {
		if re.MatchString(s) {
			errs = appendValidationErr(errs, "%s appears to contain a credential or secret", path)
			break
		}
	}
	return errs
}

func checkID(errs []string, path, id string) []string {
	if !scratchpadIDRE.MatchString(id) {
		return appendValidationErr(errs, "%s must match %s", path, scratchpadIDRE.String())
	}
	return errs
}

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

func checkEnum(errs []string, path, v string, allowed ...string) []string {
	if !oneOf(v, allowed...) {
		errs = appendValidationErr(errs, "%s must be one of %s", path, strings.Join(allowed, ", "))
	}
	return errs
}

func checkOptionalEnum(errs []string, path, v string, allowed ...string) []string {
	if v == "" {
		return errs
	}
	return checkEnum(errs, path, v, allowed...)
}

func checkTone(errs []string, path, v string) []string {
	return checkOptionalEnum(errs, path, v, "neutral", "cyan", "emerald", "purple", "amber", "rose")
}

func checkPlacement(errs []string, path string, p *domain.ScratchpadPlacement, annotation bool) []string {
	if p == nil {
		return errs
	}
	regions := []string{"auto", "top", "bottom", "left", "right", "center"}
	if annotation {
		regions = []string{"auto", "top", "bottom", "left", "right"}
	}
	errs = checkOptionalEnum(errs, path+".region", p.Region, regions...)
	if p.Order != nil && (*p.Order < 0 || *p.Order > 999) {
		errs = appendValidationErr(errs, "%s.order must be between 0 and 999", path)
	}
	return errs
}

func checkPin(errs []string, path string, pin domain.ScratchpadPin) []string {
	if math.IsNaN(pin.X) || math.IsInf(pin.X, 0) || math.IsNaN(pin.Y) || math.IsInf(pin.Y, 0) {
		return appendValidationErr(errs, "%s coordinates must be finite", path)
	}
	if math.Abs(pin.X) > maxScratchpadCoordinate || math.Abs(pin.Y) > maxScratchpadCoordinate {
		errs = appendValidationErr(errs, "%s coordinates must be within ±%d", path, maxScratchpadCoordinate)
	}
	return errs
}

func findNullJSONPath(v any, path string) (string, bool) {
	if v == nil {
		if path == "" {
			path = "document"
		}
		return path, true
	}
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			child := k
			if path != "" {
				child = path + "." + k
			}
			if found, ok := findNullJSONPath(t[k], child); ok {
				return found, true
			}
		}
	case []any:
		for i, item := range t {
			if found, ok := findNullJSONPath(item, fmt.Sprintf("%s[%d]", path, i)); ok {
				return found, true
			}
		}
	}
	return "", false
}

// decodeScratchpadDocument strictly decodes and validates a canonical
// document. rejectInputPins must be true for create/update input because pins
// are server-owned human layout state.
func decodeScratchpadDocument(raw json.RawMessage, rejectInputPins bool) (*domain.ScratchpadDocument, []string) {
	var errs []string
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, []string{"document is required"}
	}
	if len(trimmed) > maxScratchpadDocumentBytes {
		return nil, []string{fmt.Sprintf("document exceeds %d bytes", maxScratchpadDocumentBytes)}
	}
	// encoding/json silently maps explicit null onto zero-value slices,
	// structs, booleans and numbers. Schema v1 has no nullable fields, so
	// reject null recursively before typed decoding instead of treating it
	// as an omitted or false/zero value.
	var generic any
	if err := json.Unmarshal(trimmed, &generic); err == nil {
		if path, found := findNullJSONPath(generic, ""); found {
			return nil, []string{fmt.Sprintf("%s must not be null; schema v1 has no nullable fields", path)}
		}
	}

	var doc domain.ScratchpadDocument
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, []string{"document is not valid strict schema v1 JSON: " + err.Error()}
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, []string{"document must contain exactly one JSON object"}
	}

	if doc.SchemaVersion != 1 {
		errs = appendValidationErr(errs, "schema_version must be 1")
	}
	errs = checkString(errs, "meta.title", doc.Meta.Title, true, 160)
	errs = checkString(errs, "meta.subtitle", doc.Meta.Subtitle, false, 300)
	errs = checkString(errs, "meta.footer", doc.Meta.Footer, false, 300)

	if len(doc.Nodes) == 0 {
		errs = appendValidationErr(errs, "nodes must contain at least one node")
	}
	if len(doc.Nodes) > maxScratchpadNodes {
		errs = appendValidationErr(errs, "nodes exceeds limit of %d", maxScratchpadNodes)
	}
	if len(doc.Edges) > maxScratchpadEdges {
		errs = appendValidationErr(errs, "edges exceeds limit of %d", maxScratchpadEdges)
	}
	if len(doc.Zones) > maxScratchpadZones {
		errs = appendValidationErr(errs, "zones exceeds limit of %d", maxScratchpadZones)
	}
	if len(doc.Annotations) > maxScratchpadAnnotations {
		errs = appendValidationErr(errs, "annotations exceeds limit of %d", maxScratchpadAnnotations)
	}
	if len(doc.Panels) > maxScratchpadPanels {
		errs = appendValidationErr(errs, "panels exceeds limit of %d", maxScratchpadPanels)
	}

	zoneIDs := map[string]bool{}
	nodeIDs := map[string]bool{}
	allIDs := map[string]string{}
	claimID := func(id, kind, path string) {
		if prev, exists := allIDs[id]; exists {
			errs = appendValidationErr(errs, "%s id %q duplicates %s id", path, id, prev)
			return
		}
		allIDs[id] = kind
	}

	for i := range doc.Zones {
		z := &doc.Zones[i]
		path := fmt.Sprintf("zones[%d]", i)
		errs = checkID(errs, path+".id", z.ID)
		errs = checkEnum(errs, path+".type", z.Type, domain.ScratchpadZoneHost, domain.ScratchpadZoneNetwork, domain.ScratchpadZoneTrustBoundary, domain.ScratchpadZoneGroup)
		errs = checkString(errs, path+".label", z.Label, true, 160)
		errs = checkString(errs, path+".description", z.Description, false, 500)
		errs = checkTone(errs, path+".tone", z.Tone)
		errs = checkOptionalEnum(errs, path+".style", z.Style, "solid", "dashed")
		claimID(z.ID, "zone", path+".id")
		if zoneIDs[z.ID] {
			errs = appendValidationErr(errs, "%s id %q is duplicated within zones", path, z.ID)
		}
		zoneIDs[z.ID] = true
	}

	for i := range doc.Nodes {
		n := &doc.Nodes[i]
		path := fmt.Sprintf("nodes[%d]", i)
		errs = checkID(errs, path+".id", n.ID)
		errs = checkEnum(errs, path+".type", n.Type,
			domain.ScratchpadNodeActor, domain.ScratchpadNodeProcess, domain.ScratchpadNodeService,
			domain.ScratchpadNodeDatabase, domain.ScratchpadNodeState, domain.ScratchpadNodeArtifact,
			domain.ScratchpadNodeExternal, domain.ScratchpadNodeNote)
		errs = checkString(errs, path+".title", n.Title, true, 160)
		errs = checkString(errs, path+".subtitle", n.Subtitle, false, 180)
		errs = checkTone(errs, path+".tone", n.Tone)
		if n.Zone != "" && !zoneIDs[n.Zone] {
			errs = appendValidationErr(errs, "%s.zone references unknown zone %q", path, n.Zone)
		}
		if len(n.Details) > maxScratchpadNodeDetails {
			errs = appendValidationErr(errs, "%s.details exceeds limit of %d", path, maxScratchpadNodeDetails)
		}
		for j, line := range n.Details {
			lp := fmt.Sprintf("%s.details[%d]", path, j)
			errs = checkString(errs, lp+".text", line.Text, true, 240)
			errs = checkOptionalEnum(errs, lp+".tone", line.Tone, "neutral", "cyan", "emerald", "purple", "amber", "rose", "muted", "accent")
		}
		errs = checkPlacement(errs, path+".placement", n.Placement, false)
		claimID(n.ID, "node", path+".id")
		if nodeIDs[n.ID] {
			errs = appendValidationErr(errs, "%s id %q is duplicated within nodes", path, n.ID)
		}
		nodeIDs[n.ID] = true
	}

	for i := range doc.Edges {
		e := &doc.Edges[i]
		path := fmt.Sprintf("edges[%d]", i)
		errs = checkID(errs, path+".id", e.ID)
		errs = checkEnum(errs, path+".type", e.Type,
			domain.ScratchpadEdgeRequest, domain.ScratchpadEdgeDependency, domain.ScratchpadEdgeData,
			domain.ScratchpadEdgeFilesystem, domain.ScratchpadEdgeControl, domain.ScratchpadEdgeReference)
		errs = checkString(errs, path+".label", e.Label, false, 120)
		errs = checkString(errs, path+".sublabel", e.Sublabel, false, 120)
		errs = checkString(errs, path+".protocol", e.Protocol, false, 60)
		errs = checkOptionalEnum(errs, path+".transport", e.Transport, "tcp", "udp", "unix", "ipc", "internal")
		errs = checkTone(errs, path+".tone", e.Tone)
		errs = checkOptionalEnum(errs, path+".direction", e.Direction, "forward", "bidirectional")
		if e.Port != nil && (*e.Port < 1 || *e.Port > 65535) {
			errs = appendValidationErr(errs, "%s.port must be between 1 and 65535", path)
		}
		if !nodeIDs[e.Source] {
			errs = appendValidationErr(errs, "%s.source references unknown node %q", path, e.Source)
		}
		if !nodeIDs[e.Target] {
			errs = appendValidationErr(errs, "%s.target references unknown node %q", path, e.Target)
		}
		if e.Source == e.Target && e.Source != "" {
			errs = appendValidationErr(errs, "%s self-edges are not allowed", path)
		}
		claimID(e.ID, "edge", path+".id")
	}

	for i := range doc.Annotations {
		a := &doc.Annotations[i]
		path := fmt.Sprintf("annotations[%d]", i)
		errs = checkID(errs, path+".id", a.ID)
		errs = checkEnum(errs, path+".type", a.Type,
			domain.ScratchpadAnnotationNote, domain.ScratchpadAnnotationWarning, domain.ScratchpadAnnotationDecision,
			domain.ScratchpadAnnotationAssumption, domain.ScratchpadAnnotationRisk)
		errs = checkString(errs, path+".title", a.Title, false, 160)
		errs = checkString(errs, path+".body", a.Body, true, 2000)
		errs = checkTone(errs, path+".tone", a.Tone)
		if a.Zone != "" && !zoneIDs[a.Zone] {
			errs = appendValidationErr(errs, "%s.zone references unknown zone %q", path, a.Zone)
		}
		errs = checkPlacement(errs, path+".placement", a.Placement, true)
		claimID(a.ID, "annotation", path+".id")
	}

	for i := range doc.Panels {
		p := &doc.Panels[i]
		path := fmt.Sprintf("panels[%d]", i)
		errs = checkID(errs, path+".id", p.ID)
		errs = checkString(errs, path+".title", p.Title, true, 160)
		errs = checkTone(errs, path+".tone", p.Tone)
		if len(p.Bullets) == 0 {
			errs = appendValidationErr(errs, "%s.bullets must contain at least one item", path)
		}
		if len(p.Bullets) > maxScratchpadPanelBullets {
			errs = appendValidationErr(errs, "%s.bullets exceeds limit of %d", path, maxScratchpadPanelBullets)
		}
		for j, bullet := range p.Bullets {
			errs = checkString(errs, fmt.Sprintf("%s.bullets[%d]", path, j), bullet, true, 300)
		}
		claimID(p.ID, "panel", path+".id")
	}

	if doc.Legend != nil {
		errs = checkEnum(errs, "legend.mode", doc.Legend.Mode, "auto", "custom")
		if len(doc.Legend.Items) > maxScratchpadLegendItems {
			errs = appendValidationErr(errs, "legend.items exceeds limit of %d", maxScratchpadLegendItems)
		}
		for i, item := range doc.Legend.Items {
			path := fmt.Sprintf("legend.items[%d]", i)
			errs = checkString(errs, path+".label", item.Label, true, 120)
			errs = checkOptionalEnum(errs, path+".symbol", item.Symbol, "node", "edge", "boundary", "note")
			errs = checkTone(errs, path+".tone", item.Tone)
		}
	}

	if doc.Layout != nil {
		errs = checkEnum(errs, "layout.mode", doc.Layout.Mode, "auto")
		if rejectInputPins && len(doc.Layout.Pins) > 0 {
			errs = appendValidationErr(errs, "layout.pins is read-only on document create/update; use the layout endpoint")
		}
		for id, pin := range doc.Layout.Pins {
			path := "layout.pins." + id
			errs = checkID(errs, path, id)
			if !nodeIDs[id] {
				errs = appendValidationErr(errs, "%s references unknown node", path)
			}
			errs = checkPin(errs, path, pin)
		}
	}

	if len(errs) > 0 {
		return &doc, errs
	}
	return &doc, nil
}

func canonicalScratchpadJSON(doc *domain.ScratchpadDocument) (json.RawMessage, error) {
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func invalidScratchpadDocument(errs []string) error {
	de := domain.NewErr(422, "invalid_document", "scratchpad document failed validation")
	de.Details = map[string]any{"errors": errs}
	return de
}

func scratchpadPins(raw json.RawMessage) map[string]domain.ScratchpadPin {
	var doc domain.ScratchpadDocument
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Layout == nil {
		return nil
	}
	return doc.Layout.Pins
}

func mergeScratchpadPins(doc *domain.ScratchpadDocument, pins map[string]domain.ScratchpadPin) {
	if len(pins) == 0 {
		return
	}
	nodeIDs := map[string]bool{}
	for _, n := range doc.Nodes {
		nodeIDs[n.ID] = true
	}
	merged := map[string]domain.ScratchpadPin{}
	for id, pin := range pins {
		if nodeIDs[id] {
			merged[id] = pin
		}
	}
	if len(merged) == 0 {
		return
	}
	if doc.Layout == nil {
		doc.Layout = &domain.ScratchpadLayout{Mode: "auto"}
	}
	doc.Layout.Pins = merged
}

func (s *Service) requireScratchpadRead(actor domain.Actor) error {
	if !actor.Can(domain.PermScratchpadRead) {
		return domain.NewErr(403, "forbidden", "scratchpad read permission required")
	}
	return nil
}

func (s *Service) requireScratchpadWrite(actor domain.Actor) error {
	if !actor.Can(domain.PermScratchpadWrite) {
		return domain.NewErr(403, "forbidden", "scratchpad write permission required")
	}
	return nil
}

func validateScratchpadMutable(sp *domain.Scratchpad) error {
	if sp.ArchivedAt != nil {
		return domain.NewErr(409, "archived", "archived scratchpads are read-only; unarchive before modifying")
	}
	return nil
}

// ValidateScratchpad validates a candidate document without mutating state.
// Read or write permission is sufficient so write-only automation can use it.
func (s *Service) ValidateScratchpad(ctx context.Context, actor domain.Actor, raw json.RawMessage) (*ScratchpadValidationReport, error) {
	if !actor.Can(domain.PermScratchpadRead) && !actor.Can(domain.PermScratchpadWrite) {
		return nil, domain.NewErr(403, "forbidden", "scratchpad read or write permission required")
	}
	doc, errs := decodeScratchpadDocument(raw, true)
	report := &ScratchpadValidationReport{Valid: len(errs) == 0, Errors: errs}
	if doc != nil {
		report.Counts = scratchpadCounts(doc)
	}
	return report, nil
}

func (s *Service) ListScratchpads(ctx context.Context, actor domain.Actor, f sqlite.ScratchpadFilter) (*sqlite.Page[domain.ScratchpadSummary], error) {
	if err := s.requireScratchpadRead(actor); err != nil {
		return nil, err
	}
	return s.db.ListScratchpads(ctx, f)
}

func (s *Service) GetScratchpad(ctx context.Context, actor domain.Actor, id string) (*domain.Scratchpad, error) {
	if err := s.requireScratchpadRead(actor); err != nil {
		return nil, err
	}
	return s.db.GetScratchpad(ctx, id)
}

// CreateScratchpad validates and persists a new agent-authored document.
func (s *Service) CreateScratchpad(ctx context.Context, actor domain.Actor, requestID string, raw json.RawMessage, idemKey string) (int, []byte, error) {
	if err := s.requireScratchpadWrite(actor); err != nil {
		return 0, nil, err
	}
	doc, errs := decodeScratchpadDocument(raw, true)
	if len(errs) > 0 {
		return 0, nil, invalidScratchpadDocument(errs)
	}
	normalized, err := canonicalScratchpadJSON(doc)
	if err != nil {
		return 0, nil, err
	}
	sum := sha256.Sum256(normalized)
	reqHash := hex.EncodeToString(sum[:])
	sp := &domain.Scratchpad{
		ID: uuid.NewString(), Title: doc.Meta.Title, Document: normalized, Source: sourceFor(actor),
		CreatedByActorID: actor.ID, CreatedByActorType: actor.Type, CreatedByActorName: actor.Name,
	}
	var created *domain.Scratchpad
	var replay *sqlite.IdemRecord
	err = s.inWriteTx(ctx, func(tx *sql.Tx) error {
		if idemKey != "" {
			rec, err := sqlite.GetIdempotencyKeyTx(ctx, tx, idemKey, actor.ID, "create_scratchpad")
			if err != nil {
				return err
			}
			if rec != nil {
				if rec.RequestHash != reqHash {
					return domain.NewErr(409, "idempotency_conflict", "idempotency key was used with a different request")
				}
				replay = rec
				return nil
			}
		}
		var err error
		created, err = sqlite.CreateScratchpad(ctx, tx, sp)
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, actor, requestID, "create", "scratchpad", created.ID, nil, created); err != nil {
			return err
		}
		if idemKey != "" {
			body, _ := json.Marshal(map[string]any{"data": created})
			return sqlite.PutIdempotencyKey(ctx, tx, idemKey, actor.ID,
				"create_scratchpad", reqHash, http.StatusCreated, body)
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}
	if replay != nil {
		return replay.StatusCode, replay.Response, nil
	}
	body, _ := json.Marshal(map[string]any{"data": created})
	return http.StatusCreated, body, nil
}

// UpdateScratchpadDocument replaces the semantic document while preserving
// pins whose node IDs still exist in the replacement.
func (s *Service) UpdateScratchpadDocument(ctx context.Context, actor domain.Actor, requestID, id string, raw json.RawMessage, expectedVersion int) (*domain.Scratchpad, error) {
	if err := s.requireScratchpadWrite(actor); err != nil {
		return nil, err
	}
	if expectedVersion <= 0 {
		return nil, domain.NewErr(400, "if_match_required", "If-Match version is required")
	}
	doc, errs := decodeScratchpadDocument(raw, true)
	if len(errs) > 0 {
		return nil, invalidScratchpadDocument(errs)
	}

	var updated *domain.Scratchpad
	err := s.inWriteTx(ctx, func(tx *sql.Tx) error {
		cur, err := sqlite.GetScratchpadInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := validateScratchpadMutable(cur); err != nil {
			return err
		}
		if cur.Version != expectedVersion {
			return domain.ErrVersionConflict
		}
		before := *cur
		mergeScratchpadPins(doc, scratchpadPins(cur.Document))
		normalized, err := canonicalScratchpadJSON(doc)
		if err != nil {
			return err
		}
		cur.Title = doc.Meta.Title
		cur.Document = normalized
		if err := sqlite.UpdateScratchpadInTx(ctx, tx, cur); err != nil {
			return err
		}
		if err := audit(ctx, tx, actor, requestID, "update", "scratchpad", id, before, cur); err != nil {
			return err
		}
		updated = cur
		return nil
	})
	return updated, err
}

// UpdateScratchpadLayout merges human drag pins into the latest document.
// Unlike normal optimistic-concurrency writes, a stale base version is not a
// conflict: layout is an overlay and pins for removed nodes are dropped.
func (s *Service) UpdateScratchpadLayout(ctx context.Context, actor domain.Actor, requestID, id string, in ScratchpadLayoutInput) (*ScratchpadLayoutResult, error) {
	if err := s.requireScratchpadWrite(actor); err != nil {
		return nil, err
	}
	var validationErrs []string
	if in.BaseVersion < 0 {
		validationErrs = appendValidationErr(validationErrs, "base_version must be non-negative")
	}
	if len(in.Pins) > maxScratchpadNodes {
		validationErrs = appendValidationErr(validationErrs, "pins exceeds limit of %d", maxScratchpadNodes)
	}
	if len(in.Unpin) > maxScratchpadNodes {
		validationErrs = appendValidationErr(validationErrs, "unpin exceeds limit of %d", maxScratchpadNodes)
	}
	for nodeID, pin := range in.Pins {
		validationErrs = checkID(validationErrs, "pins."+nodeID, nodeID)
		validationErrs = checkPin(validationErrs, "pins."+nodeID, pin)
	}
	for _, nodeID := range in.Unpin {
		validationErrs = checkID(validationErrs, "unpin", nodeID)
	}
	if len(validationErrs) > 0 {
		de := domain.NewErr(422, "invalid_layout", "scratchpad layout failed validation")
		de.Details = map[string]any{"errors": validationErrs}
		return nil, de
	}

	var result *ScratchpadLayoutResult
	err := s.inWriteTx(ctx, func(tx *sql.Tx) error {
		cur, err := sqlite.GetScratchpadInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := validateScratchpadMutable(cur); err != nil {
			return err
		}
		before := *cur
		staleBaseVersion := in.BaseVersion != 0 && in.BaseVersion != cur.Version
		doc, errs := decodeScratchpadDocument(cur.Document, false)
		if len(errs) > 0 {
			return invalidScratchpadDocument(errs)
		}
		nodeIDs := map[string]bool{}
		for _, n := range doc.Nodes {
			nodeIDs[n.ID] = true
		}
		pins := map[string]domain.ScratchpadPin{}
		if !in.Replace && doc.Layout != nil {
			for nodeID, pin := range doc.Layout.Pins {
				pins[nodeID] = pin
			}
		}
		for _, nodeID := range in.Unpin {
			delete(pins, nodeID)
		}
		droppedMap := map[string]bool{}
		for nodeID, pin := range in.Pins {
			if nodeIDs[nodeID] {
				pins[nodeID] = pin
			} else {
				droppedMap[nodeID] = true
			}
		}
		for nodeID := range pins {
			if !nodeIDs[nodeID] {
				delete(pins, nodeID)
				droppedMap[nodeID] = true
			}
		}
		if doc.Layout == nil {
			doc.Layout = &domain.ScratchpadLayout{Mode: "auto"}
		}
		doc.Layout.Mode = "auto"
		samePins := len(doc.Layout.Pins) == len(pins) && (len(pins) == 0 || reflect.DeepEqual(doc.Layout.Pins, pins))
		if len(droppedMap) == 0 && samePins {
			// Debounced browser autosave can fire after Reset pins even when
			// there was nothing to clear. Do not create version/audit noise
			// for a byte-identical presentation overlay.
			result = &ScratchpadLayoutResult{Scratchpad: cur, StaleBaseVersion: staleBaseVersion}
			return nil
		}
		doc.Layout.Pins = pins
		normalized, err := canonicalScratchpadJSON(doc)
		if err != nil {
			return err
		}
		cur.Document = normalized
		if err := sqlite.UpdateScratchpadInTx(ctx, tx, cur); err != nil {
			return err
		}
		if err := audit(ctx, tx, actor, requestID, "update_layout", "scratchpad", id, before, cur); err != nil {
			return err
		}
		dropped := make([]string, 0, len(droppedMap))
		for nodeID := range droppedMap {
			dropped = append(dropped, nodeID)
		}
		sort.Strings(dropped)
		result = &ScratchpadLayoutResult{Scratchpad: cur, DroppedPins: dropped, StaleBaseVersion: staleBaseVersion}
		return nil
	})
	return result, err
}

func (s *Service) setScratchpadArchived(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int, archived bool) (*domain.Scratchpad, error) {
	if err := s.requireScratchpadWrite(actor); err != nil {
		return nil, err
	}
	if expectedVersion <= 0 {
		return nil, domain.NewErr(400, "if_match_required", "If-Match version is required")
	}
	var updated *domain.Scratchpad
	err := s.inWriteTx(ctx, func(tx *sql.Tx) error {
		cur, err := sqlite.GetScratchpadInTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if cur.Version != expectedVersion {
			return domain.ErrVersionConflict
		}
		already := cur.ArchivedAt != nil
		if already == archived {
			updated = cur
			return nil
		}
		before := *cur
		if archived {
			now := time.Now().UTC()
			cur.ArchivedAt = &now
		} else {
			cur.ArchivedAt = nil
		}
		if err := sqlite.UpdateScratchpadInTx(ctx, tx, cur); err != nil {
			return err
		}
		action := "archive"
		if !archived {
			action = "unarchive"
		}
		if err := audit(ctx, tx, actor, requestID, action, "scratchpad", id, before, cur); err != nil {
			return err
		}
		updated = cur
		return nil
	})
	return updated, err
}

func (s *Service) ArchiveScratchpad(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) (*domain.Scratchpad, error) {
	return s.setScratchpadArchived(ctx, actor, requestID, id, expectedVersion, true)
}

func (s *Service) UnarchiveScratchpad(ctx context.Context, actor domain.Actor, requestID, id string, expectedVersion int) (*domain.Scratchpad, error) {
	return s.setScratchpadArchived(ctx, actor, requestID, id, expectedVersion, false)
}
