// Package client is the thin remote REST client used by the ronce CLI.
// It speaks to a running Ronce API over HTTP with a bearer token and
// implements mcp.Backend so `ronce mcp` can expose the same tools over
// stdio while the server enforces authorization.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/tirai/ronce/internal/domain"
	"github.com/tirai/ronce/internal/service"
	"github.com/tirai/ronce/internal/store/sqlite"
)

// Client calls a remote Ronce API.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// New builds a client from explicit config.
func New(baseURL, token string) (*Client, error) {
	if baseURL == "" {
		return nil, fmt.Errorf("RONCE_URL is required (e.g. https://ronce.example.com)")
	}
	if token == "" {
		return nil, fmt.Errorf("RONCE_TOKEN is required (a static API token)")
	}
	return &Client{
		BaseURL: baseURL,
		Token:   token,
		HTTP:    &http.Client{Timeout: 60 * time.Second},
	}, nil
}

// APIError is the server error envelope.
type APIError struct {
	StatusCode int
	Code       string `json:"code"`
	Message    string `json:"message"`
	Details    any    `json:"details,omitempty"`
	RequestID  string `json:"request_id"`
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s (HTTP %d)", e.Message, e.StatusCode)
}

// ExitCode maps an APIError to a stable CLI exit code.
func (e *APIError) ExitCode() int {
	switch e.StatusCode {
	case 400:
		return 2
	case 401:
		return 3
	case 403:
		return 4
	case 404:
		return 5
	case 409, 412:
		return 6
	default:
		return 1
	}
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, headers map[string]string) ([]byte, int, error) {
	u := c.BaseURL + "/api/v1" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		var env APIError
		env.StatusCode = resp.StatusCode
		if json.Unmarshal(data, &env) == nil && env.Code != "" {
			return nil, resp.StatusCode, &env
		}
		return nil, resp.StatusCode, &APIError{
			StatusCode: resp.StatusCode, Code: "http_error",
			Message: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncate(string(data), 200)),
		}
	}
	return data, resp.StatusCode, nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// dataPage decodes the {data,next_cursor,has_more} envelope.
func dataPage[T any](body []byte) (*sqlite.Page[T], error) {
	var env struct {
		Data       []T    `json:"data"`
		NextCursor string `json:"next_cursor"`
		HasMore    bool   `json:"has_more"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	return &sqlite.Page[T]{Data: env.Data, NextCursor: env.NextCursor, HasMore: env.HasMore}, nil
}

func dataOf(body []byte) json.RawMessage {
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err == nil && len(env.Data) > 0 {
		return env.Data
	}
	return body
}

// ---- Backend implementation (mcp.Backend) ----

func (c *Client) ListResources(ctx context.Context, _ domain.Actor, f sqlite.ResourceFilter) (*sqlite.Page[domain.Resource], error) {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("kind", f.Kind)
	set("environment", f.Environment)
	set("status", f.Status)
	set("owner", f.Owner)
	set("tag", f.Tag)
	set("q", f.Query)
	set("cursor", f.Cursor)
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	body, _, err := c.do(ctx, "GET", "/resources", q, nil, nil)
	if err != nil {
		return nil, err
	}
	return dataPage[domain.Resource](body)
}

func (c *Client) GetResource(ctx context.Context, _ domain.Actor, id string) (*domain.Resource, error) {
	body, _, err := c.do(ctx, "GET", "/resources/"+id, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var r domain.Resource
	return &r, json.Unmarshal(dataOf(body), &r)
}

func (c *Client) ListRelationships(ctx context.Context, _ domain.Actor, f sqlite.RelationshipFilter) (*sqlite.Page[domain.Relationship], error) {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("resource_id", f.ResourceID)
	set("source_id", f.SourceID)
	set("target_id", f.TargetID)
	set("kind", f.Kind)
	set("cursor", f.Cursor)
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	body, _, err := c.do(ctx, "GET", "/relationships", q, nil, nil)
	if err != nil {
		return nil, err
	}
	return dataPage[domain.Relationship](body)
}

func (c *Client) GetRelationship(ctx context.Context, _ domain.Actor, id string) (*domain.Relationship, error) {
	body, _, err := c.do(ctx, "GET", "/relationships/"+id, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var r domain.Relationship
	return &r, json.Unmarshal(dataOf(body), &r)
}

func (c *Client) Topology(ctx context.Context, _ domain.Actor, root string, kinds []string, depth, limit int) (*service.TopologyResult, error) {
	q := url.Values{}
	if root != "" {
		q.Set("root", root)
	}
	if len(kinds) > 0 {
		q.Set("kinds", joinComma(kinds))
	}
	q.Set("depth", strconv.Itoa(depth))
	q.Set("limit", strconv.Itoa(limit))
	body, _, err := c.do(ctx, "GET", "/topology", q, nil, nil)
	if err != nil {
		return nil, err
	}
	var res service.TopologyResult
	return &res, json.Unmarshal(dataOf(body), &res)
}

func (c *Client) Dependencies(ctx context.Context, _ domain.Actor, id string, kinds []string, depth, limit int) (*service.AnalysisResult, error) {
	return c.traverse(ctx, "dependencies", id, kinds, depth, limit)
}

func (c *Client) Dependents(ctx context.Context, _ domain.Actor, id string, kinds []string, depth, limit int) (*service.AnalysisResult, error) {
	return c.traverse(ctx, "dependents", id, kinds, depth, limit)
}

func (c *Client) traverse(ctx context.Context, which, id string, kinds []string, depth, limit int) (*service.AnalysisResult, error) {
	q := url.Values{}
	if len(kinds) > 0 {
		q.Set("kinds", joinComma(kinds))
	}
	q.Set("depth", strconv.Itoa(depth))
	q.Set("limit", strconv.Itoa(limit))
	body, _, err := c.do(ctx, "GET", "/resources/"+id+"/"+which, q, nil, nil)
	if err != nil {
		return nil, err
	}
	var res service.AnalysisResult
	return &res, json.Unmarshal(dataOf(body), &res)
}

func (c *Client) Neighbors(ctx context.Context, _ domain.Actor, id string, limit int) (*service.NeighborResult, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	body, _, err := c.do(ctx, "GET", "/resources/"+id+"/neighbors", q, nil, nil)
	if err != nil {
		return nil, err
	}
	var res service.NeighborResult
	return &res, json.Unmarshal(dataOf(body), &res)
}

func (c *Client) BlastRadius(ctx context.Context, _ domain.Actor, id string, includeContains bool, depth, limit int) (*service.AnalysisResult, error) {
	q := url.Values{}
	if includeContains {
		q.Set("include_contains", "true")
	}
	q.Set("depth", strconv.Itoa(depth))
	q.Set("limit", strconv.Itoa(limit))
	body, _, err := c.do(ctx, "GET", "/resources/"+id+"/blast-radius", q, nil, nil)
	if err != nil {
		return nil, err
	}
	var res service.AnalysisResult
	return &res, json.Unmarshal(dataOf(body), &res)
}

func (c *Client) CreateResource(ctx context.Context, _ domain.Actor, _ string, in service.ResourceInput, idemKey string) (int, []byte, error) {
	h := map[string]string{}
	if idemKey != "" {
		h["Idempotency-Key"] = idemKey
	}
	body, status, err := c.do(ctx, "POST", "/resources", nil, in, h)
	return status, body, err
}

func (c *Client) UpdateResource(ctx context.Context, _ domain.Actor, _, id string, in service.ResourceInput, expectedVersion int) (*domain.Resource, error) {
	body, _, err := c.do(ctx, "PATCH", "/resources/"+id, nil, in,
		map[string]string{"If-Match": strconv.Itoa(expectedVersion)})
	if err != nil {
		return nil, err
	}
	var r domain.Resource
	return &r, json.Unmarshal(dataOf(body), &r)
}

func (c *Client) RetireResource(ctx context.Context, _ domain.Actor, _, id string, expectedVersion int) error {
	_, _, err := c.do(ctx, "DELETE", "/resources/"+id, nil, nil,
		map[string]string{"If-Match": strconv.Itoa(expectedVersion)})
	return err
}

func (c *Client) CreateRelationship(ctx context.Context, _ domain.Actor, _ string, in service.RelationshipInput) (*domain.Relationship, error) {
	body, _, err := c.do(ctx, "POST", "/relationships", nil, in, nil)
	if err != nil {
		return nil, err
	}
	var r domain.Relationship
	return &r, json.Unmarshal(dataOf(body), &r)
}

func (c *Client) UpdateRelationship(ctx context.Context, _ domain.Actor, _, id string, in service.RelationshipInput, expectedVersion int) (*domain.Relationship, error) {
	body, _, err := c.do(ctx, "PATCH", "/relationships/"+id, nil, in,
		map[string]string{"If-Match": strconv.Itoa(expectedVersion)})
	if err != nil {
		return nil, err
	}
	var r domain.Relationship
	return &r, json.Unmarshal(dataOf(body), &r)
}

func (c *Client) DeleteRelationship(ctx context.Context, _ domain.Actor, _, id string, expectedVersion int) error {
	_, _, err := c.do(ctx, "DELETE", "/relationships/"+id, nil, nil,
		map[string]string{"If-Match": strconv.Itoa(expectedVersion)})
	return err
}

func (c *Client) ListAuditEvents(ctx context.Context, _ domain.Actor, f sqlite.AuditFilter) (*sqlite.Page[domain.AuditEvent], error) {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("entity_type", f.EntityType)
	set("entity_id", f.EntityID)
	set("actor_id", f.ActorID)
	set("action", f.Action)
	set("cursor", f.Cursor)
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	body, _, err := c.do(ctx, "GET", "/audit-events", q, nil, nil)
	if err != nil {
		return nil, err
	}
	return dataPage[domain.AuditEvent](body)
}

func (c *Client) DocumentationGaps(ctx context.Context, actor domain.Actor, staleDays, limit int) ([]service.DocumentationGap, error) {
	return c.ListDocumentationGaps(ctx, actor, staleDays, limit, false)
}

func (c *Client) ListDocumentationGaps(ctx context.Context, _ domain.Actor, staleDays, limit int, includeIgnored bool) ([]service.DocumentationGap, error) {
	q := url.Values{}
	if includeIgnored {
		q.Set("include_ignored", "true")
	}
	if staleDays > 0 {
		q.Set("stale_days", strconv.Itoa(staleDays))
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	body, _, err := c.do(ctx, "GET", "/gaps", q, nil, nil)
	if err != nil {
		return nil, err
	}
	var gaps []service.DocumentationGap
	return gaps, json.Unmarshal(dataOf(body), &gaps)
}

func (c *Client) IgnoreGap(ctx context.Context, _ domain.Actor, _, id, issue string, in service.GapIgnoreInput) (*sqlite.GapIgnore, error) {
	body, _, err := c.do(ctx, "POST", "/resources/"+url.PathEscape(id)+"/gaps/"+url.PathEscape(issue)+"/ignore", nil, in, nil)
	if err != nil {
		return nil, err
	}
	var result sqlite.GapIgnore
	return &result, json.Unmarshal(dataOf(body), &result)
}

func (c *Client) RestoreGap(ctx context.Context, _ domain.Actor, _, id, issue string) error {
	_, _, err := c.do(ctx, "DELETE", "/resources/"+url.PathEscape(id)+"/gaps/"+url.PathEscape(issue)+"/ignore", nil, nil, nil)
	return err
}

func (c *Client) Dashboard(ctx context.Context, _ domain.Actor) (*service.Dashboard, error) {
	body, _, err := c.do(ctx, "GET", "/dashboard", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var d service.Dashboard
	return &d, json.Unmarshal(dataOf(body), &d)
}

func (c *Client) ListResourceKinds(ctx context.Context, _ domain.Actor) ([]domain.Kind, error) {
	return c.listKinds(ctx, "/resource-kinds")
}

func (c *Client) ListRelationshipKinds(ctx context.Context, _ domain.Actor) ([]domain.Kind, error) {
	return c.listKinds(ctx, "/relationship-kinds")
}

func (c *Client) listKinds(ctx context.Context, path string) ([]domain.Kind, error) {
	body, _, err := c.do(ctx, "GET", path, nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var kinds []domain.Kind
	return kinds, json.Unmarshal(dataOf(body), &kinds)
}

func (c *Client) EdgeRules(ctx context.Context, _ domain.Actor) (map[string]map[string][]string, error) {
	body, _, err := c.do(ctx, "GET", "/edge-rules", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var rules map[string]map[string][]string
	return rules, json.Unmarshal(dataOf(body), &rules)
}

func (c *Client) ExportGraph(ctx context.Context, _ domain.Actor) (*service.GraphDocument, error) {
	body, _, err := c.do(ctx, "GET", "/export", nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var doc service.GraphDocument
	return &doc, json.Unmarshal(body, &doc)
}

func (c *Client) ValidateImport(ctx context.Context, _ domain.Actor, doc *service.GraphDocument) (*service.ImportReport, error) {
	body, _, err := c.do(ctx, "POST", "/import/validate", nil, doc, nil)
	if err != nil {
		return nil, err
	}
	var rep service.ImportReport
	return &rep, json.Unmarshal(dataOf(body), &rep)
}

func (c *Client) ImportGraph(ctx context.Context, _ domain.Actor, _ string, doc *service.GraphDocument, skipConflicts bool, idemKey string) (*service.ImportReport, error) {
	q := url.Values{}
	if skipConflicts {
		q.Set("conflict", "skip")
	}
	h := map[string]string{}
	if idemKey != "" {
		h["Idempotency-Key"] = idemKey
	}
	body, _, err := c.do(ctx, "POST", "/import", q, doc, h)
	if err != nil {
		return nil, err
	}
	var rep service.ImportReport
	return &rep, json.Unmarshal(dataOf(body), &rep)
}

func (c *Client) Version(ctx context.Context) (string, error) {
	// Version is outside /api/v1 per-handler? It is registered under it.
	body, _, err := c.do(ctx, "GET", "/version", nil, nil, nil)
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	return v.Version, json.Unmarshal(body, &v)
}

func joinComma(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

// ---- Scratchpads ----

func (c *Client) ListScratchpads(ctx context.Context, _ domain.Actor, f sqlite.ScratchpadFilter) (*sqlite.Page[domain.ScratchpadSummary], error) {
	q := url.Values{}
	if f.Query != "" {
		q.Set("q", f.Query)
	}
	if f.IncludeArchived {
		q.Set("include_archived", "true")
	}
	if f.Cursor != "" {
		q.Set("cursor", f.Cursor)
	}
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	body, _, err := c.do(ctx, "GET", "/scratchpads", q, nil, nil)
	if err != nil {
		return nil, err
	}
	return dataPage[domain.ScratchpadSummary](body)
}

func (c *Client) GetScratchpad(ctx context.Context, _ domain.Actor, id string) (*domain.Scratchpad, error) {
	body, _, err := c.do(ctx, "GET", "/scratchpads/"+url.PathEscape(id), nil, nil, nil)
	if err != nil {
		return nil, err
	}
	var sp domain.Scratchpad
	return &sp, json.Unmarshal(dataOf(body), &sp)
}

func (c *Client) ValidateScratchpad(ctx context.Context, _ domain.Actor, raw json.RawMessage) (*service.ScratchpadValidationReport, error) {
	body, _, err := c.do(ctx, "POST", "/scratchpads/validate", nil,
		map[string]json.RawMessage{"document": raw}, nil)
	if err != nil {
		return nil, err
	}
	var report service.ScratchpadValidationReport
	return &report, json.Unmarshal(dataOf(body), &report)
}

func (c *Client) CreateScratchpad(ctx context.Context, _ domain.Actor, _ string, raw json.RawMessage, idemKey string) (int, []byte, error) {
	h := map[string]string{}
	if idemKey != "" {
		h["Idempotency-Key"] = idemKey
	}
	body, status, err := c.do(ctx, "POST", "/scratchpads", nil,
		map[string]json.RawMessage{"document": raw}, h)
	return status, body, err
}

func (c *Client) UpdateScratchpadDocument(ctx context.Context, _ domain.Actor, _, id string, raw json.RawMessage, expectedVersion int) (*domain.Scratchpad, error) {
	body, _, err := c.do(ctx, "PUT", "/scratchpads/"+url.PathEscape(id)+"/document", nil,
		map[string]json.RawMessage{"document": raw},
		map[string]string{"If-Match": strconv.Itoa(expectedVersion)})
	if err != nil {
		return nil, err
	}
	var sp domain.Scratchpad
	return &sp, json.Unmarshal(dataOf(body), &sp)
}

func (c *Client) UpdateScratchpadLayout(ctx context.Context, _ domain.Actor, _, id string, in service.ScratchpadLayoutInput) (*service.ScratchpadLayoutResult, error) {
	body, _, err := c.do(ctx, "PATCH", "/scratchpads/"+url.PathEscape(id)+"/layout", nil, in, nil)
	if err != nil {
		return nil, err
	}
	var res service.ScratchpadLayoutResult
	return &res, json.Unmarshal(dataOf(body), &res)
}

func (c *Client) ArchiveScratchpad(ctx context.Context, _ domain.Actor, _, id string, expectedVersion int) (*domain.Scratchpad, error) {
	return c.setScratchpadArchive(ctx, id, expectedVersion, true)
}

func (c *Client) UnarchiveScratchpad(ctx context.Context, _ domain.Actor, _, id string, expectedVersion int) (*domain.Scratchpad, error) {
	return c.setScratchpadArchive(ctx, id, expectedVersion, false)
}

func (c *Client) setScratchpadArchive(ctx context.Context, id string, expectedVersion int, archived bool) (*domain.Scratchpad, error) {
	action := "unarchive"
	if archived {
		action = "archive"
	}
	body, _, err := c.do(ctx, "POST", "/scratchpads/"+url.PathEscape(id)+"/"+action, nil, nil,
		map[string]string{"If-Match": strconv.Itoa(expectedVersion)})
	if err != nil {
		return nil, err
	}
	var sp domain.Scratchpad
	return &sp, json.Unmarshal(dataOf(body), &sp)
}
