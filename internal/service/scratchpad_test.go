package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
)

var scratchpadToken = domain.Actor{Type: "token", ID: "sp-t1", Name: "scratchpad-agent",
	Scopes: []string{domain.ScopeScratchpadRead, domain.ScopeScratchpadWrite}}

func scratchpadDoc(title string, nodeIDs ...string) json.RawMessage {
	nodes := make([]map[string]any, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		nodes = append(nodes, map[string]any{
			"id": id, "type": "process", "title": "Node " + id, "zone": "host",
			"details": []map[string]string{{"text": "systemd: " + id + ".service"}},
		})
	}
	doc := map[string]any{
		"schema_version": 1,
		"meta":           map[string]any{"title": title, "subtitle": "test architecture"},
		"zones":          []map[string]any{{"id": "host", "type": "host", "label": "Host / VM", "tone": "amber"}},
		"nodes":          nodes,
		"panels":         []map[string]any{{"id": "notes", "title": "Notes", "bullets": []string{"visual draft only"}}},
		"layout":         map[string]any{"mode": "auto"},
	}
	if len(nodeIDs) > 1 {
		doc["edges"] = []map[string]any{{
			"id": "flow", "source": nodeIDs[0], "target": nodeIDs[1], "type": "request",
			"label": "TCP", "transport": "tcp", "port": 9000,
		}}
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return raw
}

func createTestScratchpad(t *testing.T, svc *service.Service, actor domain.Actor, raw json.RawMessage, key string) *domain.Scratchpad {
	t.Helper()
	status, body, err := svc.CreateScratchpad(context.Background(), actor, "req", raw, key)
	if err != nil {
		t.Fatalf("create scratchpad: %v", err)
	}
	if status != 201 {
		t.Fatalf("create scratchpad status = %d, want 201", status)
	}
	var env struct {
		Data domain.Scratchpad `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	return &env.Data
}

func scratchpadPins(t *testing.T, sp *domain.Scratchpad) map[string]domain.ScratchpadPin {
	t.Helper()
	var doc domain.ScratchpadDocument
	if err := json.Unmarshal(sp.Document, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Layout == nil {
		return nil
	}
	return doc.Layout.Pins
}

func TestScratchpadValidationStrict(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()

	report, err := svc.ValidateScratchpad(ctx, scratchpadToken, scratchpadDoc("Valid", "nginx", "php-fpm"))
	if err != nil {
		t.Fatal(err)
	}
	if !report.Valid || report.Counts.Nodes != 2 || report.Counts.Edges != 1 || report.Counts.Zones != 1 {
		t.Fatalf("valid document rejected or wrong counts: %+v", report)
	}

	cases := map[string]string{
		"unknown field":       `{"schema_version":1,"meta":{"title":"x"},"nodes":[{"id":"a","type":"process","title":"a"}],"surprise":true}`,
		"unknown node type":   `{"schema_version":1,"meta":{"title":"x"},"nodes":[{"id":"a","type":"vpc","title":"a"}]}`,
		"unknown edge node":   `{"schema_version":1,"meta":{"title":"x"},"nodes":[{"id":"a","type":"process","title":"a"}],"edges":[{"id":"e","source":"a","target":"missing","type":"request"}]}`,
		"input pins rejected": `{"schema_version":1,"meta":{"title":"x"},"nodes":[{"id":"a","type":"process","title":"a"}],"layout":{"mode":"auto","pins":{"a":{"x":1,"y":2}}}}`,
		"secret text":         `{"schema_version":1,"meta":{"title":"x"},"nodes":[{"id":"a","type":"process","title":"a","details":[{"text":"password=supersecret"}]}]}`,
		"duplicate id":        `{"schema_version":1,"meta":{"title":"x"},"zones":[{"id":"a","type":"host","label":"host"}],"nodes":[{"id":"a","type":"process","title":"a"}]}`,
		"explicit null array": `{"schema_version":1,"meta":{"title":"x"},"nodes":[{"id":"a","type":"process","title":"a"}],"edges":null}`,
		"explicit null bool":  `{"schema_version":1,"meta":{"title":"x"},"nodes":[{"id":"a","type":"process","title":"a"},{"id":"b","type":"process","title":"b"}],"edges":[{"id":"e","source":"a","target":"b","type":"request","dashed":null}]}`,
		"whitespace title":    `{"schema_version":1,"meta":{"title":"   "},"nodes":[{"id":"a","type":"process","title":"a"}]}`,
	}
	for name, raw := range cases {
		report, err := svc.ValidateScratchpad(ctx, scratchpadToken, json.RawMessage(raw))
		if err != nil {
			t.Fatalf("%s: validate error: %v", name, err)
		}
		if report.Valid {
			t.Fatalf("%s: invalid document accepted", name)
		}
	}
}

func TestScratchpadScopesAreSeparateFromInventory(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()

	// A graph-write token cannot write scratchpads.
	if _, _, err := svc.CreateScratchpad(ctx, rwToken, "r", scratchpadDoc("Nope", "a"), ""); err == nil {
		t.Fatal("graph write token created a scratchpad")
	} else {
		var de *domain.Err
		if !errors.As(err, &de) || de.Code != "forbidden" {
			t.Fatalf("want forbidden for graph token, got %v", err)
		}
	}

	// A scratchpad-write token can write scratchpads but not inventory.
	sp := createTestScratchpad(t, svc, scratchpadToken, scratchpadDoc("Scoped", "a"), "")
	if sp.ID == "" {
		t.Fatal("missing scratchpad id")
	}
	if _, _, err := svc.CreateResource(ctx, scratchpadToken, "r", resInput("server", "isolation-test"), ""); err == nil {
		t.Fatal("scratchpad token created inventory resource")
	}
}

func TestScratchpadListOrdersByUpdatedAndPaginates(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	first := createTestScratchpad(t, svc, scratchpadToken, scratchpadDoc("First", "alpha"), "")
	second := createTestScratchpad(t, svc, scratchpadToken, scratchpadDoc("Second", "beta"), "")

	// Storage timestamps have millisecond precision. Make the first row's
	// layout write unambiguously newer than the second row's create.
	time.Sleep(5 * time.Millisecond)
	res, err := svc.UpdateScratchpadLayout(ctx, scratchpadToken, "r", first.ID, service.ScratchpadLayoutInput{
		Pins: map[string]domain.ScratchpadPin{"alpha": {X: 1, Y: 2}},
	})
	if err != nil {
		t.Fatal(err)
	}
	first = res.Scratchpad

	page, err := svc.ListScratchpads(ctx, scratchpadToken, sqlite.ScratchpadFilter{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 || page.Data[0].ID != first.ID || !page.HasMore || page.NextCursor == "" {
		t.Fatalf("first page: %+v", page)
	}
	page, err = svc.ListScratchpads(ctx, scratchpadToken, sqlite.ScratchpadFilter{Limit: 1, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 || page.Data[0].ID != second.ID || page.HasMore {
		t.Fatalf("second page: %+v", page)
	}
}

func TestScratchpadCreateIdempotentReplay(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	raw := scratchpadDoc("Idempotent", "a")

	_, first, err := svc.CreateScratchpad(ctx, scratchpadToken, "r1", raw, "scratch-key")
	if err != nil {
		t.Fatal(err)
	}
	status, second, err := svc.CreateScratchpad(ctx, scratchpadToken, "r2", raw, "scratch-key")
	if err != nil {
		t.Fatal(err)
	}
	if status != 201 || string(first) != string(second) {
		t.Fatalf("replay status/body mismatch: status=%d first=%s second=%s", status, first, second)
	}
	page, err := svc.ListScratchpads(ctx, scratchpadToken, sqlite.ScratchpadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 {
		t.Fatalf("replay created duplicates: %d rows", len(page.Data))
	}
}

func TestScratchpadDocumentUpdatePreservesSurvivingPins(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	sp := createTestScratchpad(t, svc, scratchpadToken, scratchpadDoc("Pinned", "alpha", "beta"), "")

	res, err := svc.UpdateScratchpadLayout(ctx, scratchpadToken, "r", sp.ID, service.ScratchpadLayoutInput{
		BaseVersion: sp.Version,
		Pins: map[string]domain.ScratchpadPin{
			"alpha": {X: 120, Y: 80},
			"beta":  {X: 420, Y: 80},
		},
	})
	if err != nil {
		t.Fatalf("layout update: %v", err)
	}
	sp = res.Scratchpad

	// The full replacement removes beta. The beta pin must be dropped while
	// alpha's human pin survives the agent-authored semantic update.
	updated, err := svc.UpdateScratchpadDocument(ctx, scratchpadToken, "r", sp.ID,
		scratchpadDoc("Pinned smaller", "alpha"), sp.Version)
	if err != nil {
		t.Fatalf("document update: %v", err)
	}
	pins := scratchpadPins(t, updated)
	if len(pins) != 1 || pins["alpha"].X != 120 || pins["alpha"].Y != 80 {
		t.Fatalf("pins after document update: %+v", pins)
	}
}

func TestScratchpadLayoutMergesLatestVersion(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	sp := createTestScratchpad(t, svc, scratchpadToken, scratchpadDoc("Layout merge", "alpha", "beta"), "")
	updated, err := svc.UpdateScratchpadDocument(ctx, scratchpadToken, "r", sp.ID,
		scratchpadDoc("Layout merge v2", "alpha", "beta"), sp.Version)
	if err != nil {
		t.Fatal(err)
	}

	// BaseVersion is deliberately diagnostic only: a stale layout autosave is
	// an overlay merge, not a destructive optimistic-concurrency write.
	res, err := svc.UpdateScratchpadLayout(ctx, scratchpadToken, "r", updated.ID, service.ScratchpadLayoutInput{
		BaseVersion: 1,
		Pins: map[string]domain.ScratchpadPin{
			"alpha":   {X: 10, Y: 20},
			"missing": {X: 30, Y: 40},
		},
	})
	if err != nil {
		t.Fatalf("stale layout merge rejected: %v", err)
	}
	if len(res.DroppedPins) != 1 || res.DroppedPins[0] != "missing" {
		t.Fatalf("dropped pins: %+v", res.DroppedPins)
	}
	pins := scratchpadPins(t, res.Scratchpad)
	if len(pins) != 1 || pins["alpha"].X != 10 {
		t.Fatalf("merged pins: %+v", pins)
	}
}

func TestScratchpadNoopLayoutDoesNotIncrementVersion(t *testing.T) {
	svc := newTestSvc(t)
	sp := createTestScratchpad(t, svc, scratchpadToken, scratchpadDoc("Noop", "alpha"), "")
	res, err := svc.UpdateScratchpadLayout(context.Background(), scratchpadToken, "r", sp.ID, service.ScratchpadLayoutInput{
		Pins:    map[string]domain.ScratchpadPin{},
		Replace: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scratchpad.Version != sp.Version {
		t.Fatalf("noop layout version = %d, want %d", res.Scratchpad.Version, sp.Version)
	}
}

func TestScratchpadArchiveLifecycle(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	sp := createTestScratchpad(t, svc, scratchpadToken, scratchpadDoc("Lifecycle", "alpha"), "")

	if _, err := svc.ArchiveScratchpad(ctx, scratchpadToken, "r", sp.ID, sp.Version+99); err == nil {
		t.Fatal("archive accepted stale version")
	}
	archived, err := svc.ArchiveScratchpad(ctx, scratchpadToken, "r", sp.ID, sp.Version)
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if archived.ArchivedAt == nil {
		t.Fatal("archived_at not set")
	}
	if _, err := svc.UpdateScratchpadDocument(ctx, scratchpadToken, "r", sp.ID,
		scratchpadDoc("Nope", "alpha"), archived.Version); err == nil {
		t.Fatal("archived document update accepted")
	}
	if _, err := svc.UpdateScratchpadLayout(ctx, scratchpadToken, "r", sp.ID, service.ScratchpadLayoutInput{
		Pins: map[string]domain.ScratchpadPin{"alpha": {X: 1, Y: 2}},
	}); err == nil {
		t.Fatal("archived layout update accepted")
	}

	page, err := svc.ListScratchpads(ctx, scratchpadToken, sqlite.ScratchpadFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 0 {
		t.Fatalf("archived scratchpad visible in default list: %+v", page.Data)
	}
	page, err = svc.ListScratchpads(ctx, scratchpadToken, sqlite.ScratchpadFilter{IncludeArchived: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Data) != 1 {
		t.Fatalf("include_archived list: %+v", page.Data)
	}

	unarchived, err := svc.UnarchiveScratchpad(ctx, scratchpadToken, "r", sp.ID, archived.Version)
	if err != nil {
		t.Fatalf("unarchive: %v", err)
	}
	if unarchived.ArchivedAt != nil {
		t.Fatal("archived_at still set after unarchive")
	}
	if _, err := svc.UpdateScratchpadLayout(ctx, scratchpadToken, "r", sp.ID, service.ScratchpadLayoutInput{
		Pins: map[string]domain.ScratchpadPin{"alpha": {X: 1, Y: 2}},
	}); err != nil {
		t.Fatalf("layout still read-only after unarchive: %v", err)
	}
}

func TestScratchpadMutationsAreAudited(t *testing.T) {
	svc := newTestSvc(t)
	ctx := context.Background()
	sp := createTestScratchpad(t, svc, scratchpadToken, scratchpadDoc("Audited", "alpha"), "")
	if _, err := svc.UpdateScratchpadLayout(ctx, scratchpadToken, "r", sp.ID, service.ScratchpadLayoutInput{
		Pins: map[string]domain.ScratchpadPin{"alpha": {X: 1, Y: 2}},
	}); err != nil {
		t.Fatal(err)
	}

	events, err := svc.ListAuditEvents(ctx, admin, sqlite.AuditFilter{EntityType: "scratchpad", EntityID: sp.ID})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]int{}
	for _, event := range events.Data {
		actions[event.Action]++
	}
	if actions["create"] != 1 || actions["update_layout"] != 1 {
		t.Fatalf("scratchpad audit actions: %+v", actions)
	}
}

func TestScratchpadWriteOnlyTokenCanValidate(t *testing.T) {
	svc := newTestSvc(t)
	writeOnly := domain.Actor{Type: "token", ID: "sp-write-only", Scopes: []string{domain.ScopeScratchpadWrite}}
	report, err := svc.ValidateScratchpad(context.Background(), writeOnly, scratchpadDoc("Validate", "a"))
	if err != nil {
		t.Fatal(err)
	}
	if !report.Valid {
		t.Fatalf("write-only token could not validate: %+v", report.Errors)
	}
	if _, err := svc.ListScratchpads(context.Background(), writeOnly, sqlite.ScratchpadFilter{}); err == nil {
		t.Fatal("write-only token listed scratchpads")
	}
}

func TestScratchpadValidationErrorDetails(t *testing.T) {
	svc := newTestSvc(t)
	_, _, err := svc.CreateScratchpad(context.Background(), scratchpadToken, "r",
		json.RawMessage(`{"schema_version":1,"meta":{"title":"x"},"nodes":[{"id":"a","type":"bad","title":"a"}]}`), "")
	var de *domain.Err
	if !errors.As(err, &de) || de.Code != "invalid_document" {
		t.Fatalf("want invalid_document, got %v", err)
	}
	details, ok := de.Details.(map[string]any)
	if !ok {
		t.Fatalf("validation details missing map: %+v", de.Details)
	}
	raw, ok := details["errors"].([]string)
	if !ok || len(raw) == 0 || !strings.Contains(raw[0], "nodes[0].type") {
		t.Fatalf("validation details missing path errors: %+v", de.Details)
	}
}
