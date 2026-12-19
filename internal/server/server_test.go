package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"forge.alexghr.me/codex/gsc-mcp/internal/gsc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newMockGSCServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/webmasters/v3/sites":
			_, _ = io.WriteString(w, `{"siteEntry":[{"siteUrl":"sc-domain:alexghr.me","permissionLevel":"SITE_RESTRICTED_USER"}]}`)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/webmasters/v3/sites/sc-domain:alexghr.me":
			_, _ = io.WriteString(w, `{"siteUrl":"sc-domain:alexghr.me","permissionLevel":"SITE_RESTRICTED_USER"}`)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/webmasters/v3/sites/sc-domain:forbidden.example":
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"code":403,"message":"Access denied","status":"PERMISSION_DENIED"}}`)
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/webmasters/v3/sites/sc-domain:alexghr.me/searchAnalytics/query":
			_, _ = io.WriteString(w, `{"rows":[{"keys":["gsc mcp"],"clicks":7,"impressions":100,"ctr":0.07,"position":3.5}],"responseAggregationType":"BY_PROPERTY"}`)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/webmasters/v3/sites/sc-domain:alexghr.me/sitemaps":
			_, _ = io.WriteString(w, `{"sitemap":[{"path":"https://www.alexghr.me/sitemap.xml","warnings":"0","errors":"0"}]}`)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/webmasters/v3/sites/sc-domain:alexghr.me/sitemaps/https:%2F%2Fwww.alexghr.me%2Fsitemap.xml":
			_, _ = io.WriteString(w, `{"path":"https://www.alexghr.me/sitemap.xml","contents":[{"type":"WEB","submitted":"15"}]}`)
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/v1/urlInspection/index:inspect":
			_, _ = io.WriteString(w, `{"inspectionResult":{"indexStatusResult":{"verdict":"PASS","coverageState":"Submitted and indexed"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newTestHandler(t *testing.T, gscSrv *httptest.Server, verifier *TokenVerifier) http.Handler {
	t.Helper()
	client, err := gsc.NewClient(gscSrv.Client(), gscSrv.URL)
	if err != nil {
		t.Fatalf("gsc.NewClient: %v", err)
	}
	h, err := NewHandler(Options{
		Client:   client,
		Verifier: verifier,
		Version:  "test",
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return h
}

func TestHealthzUnauthenticated(t *testing.T) {
	verifier, err := NewStaticTokenVerifier("super-secret-token")
	if err != nil {
		t.Fatalf("NewStaticTokenVerifier: %v", err)
	}
	h := newTestHandler(t, newMockGSCServer(t), verifier)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if rec.Body.String() != "ok\n" {
		t.Fatalf("body = %q, want %q", rec.Body.String(), "ok\n")
	}
}

func TestBearerAuthRejectsUnauthorized(t *testing.T) {
	verifier, err := NewStaticTokenVerifier("correct-token")
	if err != nil {
		t.Fatalf("NewStaticTokenVerifier: %v", err)
	}
	h := newTestHandler(t, newMockGSCServer(t), verifier)

	cases := []struct {
		name string
		auth string
	}{
		{name: "missing header", auth: ""},
		{name: "wrong scheme", auth: "Basic YWRtaW46cGFzcw=="},
		{name: "empty bearer", auth: "Bearer "},
		{name: "wrong token", auth: "Bearer wrong-token"},
		{name: "trailing space", auth: "Bearer correct-token "},
		{name: "prefix only", auth: "Bearer correct-toke"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", strings.NewReader(`{}`))
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			if got := rec.Header().Get("WWW-Authenticate"); got == "" {
				t.Error("expected WWW-Authenticate header on 401")
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}
		})
	}
}

func TestFileTokenVerifierSupportsRotationAndFailsClosed(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenPath, []byte("token-v1\n"), 0o600); err != nil {
		t.Fatalf("write token file: %v", err)
	}

	verifier, err := NewFileTokenVerifier(tokenPath)
	if err != nil {
		t.Fatalf("NewFileTokenVerifier: %v", err)
	}

	protected := BearerAuth(verifier, nil, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))

	doReq := func(token string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		protected.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := doReq("token-v1"); code != http.StatusNoContent {
		t.Fatalf("v1 token status = %d, want 204", code)
	}
	if code := doReq("token-v2"); code != http.StatusUnauthorized {
		t.Fatalf("v2 token before rotation status = %d, want 401", code)
	}

	if err := os.WriteFile(tokenPath, []byte("token-v2\n"), 0o600); err != nil {
		t.Fatalf("rotate token file: %v", err)
	}
	if code := doReq("token-v1"); code != http.StatusUnauthorized {
		t.Fatalf("v1 token after rotation status = %d, want 401", code)
	}
	if code := doReq("token-v2"); code != http.StatusNoContent {
		t.Fatalf("v2 token after rotation status = %d, want 204", code)
	}

	if err := os.Remove(tokenPath); err != nil {
		t.Fatalf("remove token file: %v", err)
	}
	if code := doReq("token-v2"); code != http.StatusInternalServerError {
		t.Fatalf("deleted token file status = %d, want 500 (fail closed)", code)
	}
}

type authHostRoundTripper struct {
	base  http.RoundTripper
	token string
	host  string
}

func (rt *authHostRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+rt.token)
	if rt.host != "" {
		clone.Host = rt.host
	}
	return rt.base.RoundTrip(clone)
}

func TestMCPStreamableHTTPEndToEnd(t *testing.T) {
	const bearerToken = "e2e-high-entropy-token"
	verifier, err := NewStaticTokenVerifier(bearerToken)
	if err != nil {
		t.Fatalf("NewStaticTokenVerifier: %v", err)
	}

	gscSrv := newMockGSCServer(t)
	mcpSrv := httptest.NewServer(newTestHandler(t, gscSrv, verifier))
	t.Cleanup(mcpSrv.Close)

	// Simulate requests forwarded through Caddy on trip with a non-localhost Host header.
	httpClient := &http.Client{
		Transport: &authHostRoundTripper{
			base:  mcpSrv.Client().Transport,
			token: bearerToken,
			host:  "trip.spotted-gar.ts.net",
		},
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint:   mcpSrv.URL + "/mcp",
		HTTPClient: httpClient,
	}, nil)
	if err != nil {
		t.Fatalf("MCP client connect: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })

	// 1. Verify exact set of read-only tools and annotations.
	toolsResp, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	wantTools := []string{
		"get_site",
		"get_sitemap",
		"inspect_url",
		"list_sitemaps",
		"list_sites",
		"query_search_analytics",
	}
	var gotTools []string
	for _, tool := range toolsResp.Tools {
		gotTools = append(gotTools, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %q missing ReadOnlyHint=true", tool.Name)
		}
		if tool.Annotations != nil && (tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint) {
			t.Errorf("tool %q missing DestructiveHint=false", tool.Name)
		}
	}
	slices.Sort(gotTools)
	if !slices.Equal(gotTools, wantTools) {
		t.Fatalf("tools = %v, want %v", gotTools, wantTools)
	}

	// 2. Call each of the 6 read-only tools end-to-end.
	callAndDecode := func(name string, args map[string]any) map[string]any {
		t.Helper()
		res, err := session.CallTool(t.Context(), &mcp.CallToolParams{
			Name:      name,
			Arguments: args,
		})
		if err != nil {
			t.Fatalf("CallTool(%s): %v", name, err)
		}
		if res.IsError {
			t.Fatalf("CallTool(%s) returned tool error: %+v", name, res.Content)
		}
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("marshal structured content for %s: %v", name, err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal structured content for %s: %v", name, err)
		}
		return m
	}

	sitesOut := callAndDecode("list_sites", map[string]any{})
	if len(sitesOut["sites"].([]any)) != 1 {
		t.Errorf("list_sites output = %+v", sitesOut)
	}

	siteOut := callAndDecode("get_site", map[string]any{"siteUrl": "sc-domain:alexghr.me"})
	if siteOut["siteUrl"] != "sc-domain:alexghr.me" {
		t.Errorf("get_site output = %+v", siteOut)
	}

	saOut := callAndDecode("query_search_analytics", map[string]any{
		"siteUrl":    "sc-domain:alexghr.me",
		"startDate":  "2026-12-01",
		"endDate":    "2026-12-15",
		"dimensions": []string{"query"},
	})
	if len(saOut["rows"].([]any)) != 1 {
		t.Errorf("query_search_analytics output = %+v", saOut)
	}

	sitemapsOut := callAndDecode("list_sitemaps", map[string]any{"siteUrl": "sc-domain:alexghr.me"})
	if len(sitemapsOut["sitemaps"].([]any)) != 1 {
		t.Errorf("list_sitemaps output = %+v", sitemapsOut)
	}

	sitemapOut := callAndDecode("get_sitemap", map[string]any{
		"siteUrl":  "sc-domain:alexghr.me",
		"feedpath": "https://www.alexghr.me/sitemap.xml",
	})
	if sitemapOut["path"] != "https://www.alexghr.me/sitemap.xml" {
		t.Errorf("get_sitemap output = %+v", sitemapOut)
	}

	inspectOut := callAndDecode("inspect_url", map[string]any{
		"siteUrl":       "sc-domain:alexghr.me",
		"inspectionUrl": "https://www.alexghr.me/",
	})
	inspResult := inspectOut["inspectionResult"].(map[string]any)
	idx := inspResult["indexStatusResult"].(map[string]any)
	if idx["verdict"] != "PASS" {
		t.Errorf("inspect_url output = %+v", inspectOut)
	}

	// 3. Upstream API errors return IsError=true without leaking server credentials.
	errRes, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name:      "get_site",
		Arguments: map[string]any{"siteUrl": "sc-domain:forbidden.example"},
	})
	if err != nil {
		t.Fatalf("CallTool(forbidden): %v", err)
	}
	if !errRes.IsError {
		t.Fatalf("expected IsError=true on upstream 403, got %+v", errRes)
	}
	if len(errRes.Content) == 0 {
		t.Fatalf("expected error text content")
	}
	textContent, ok := errRes.Content[0].(*mcp.TextContent)
	if !ok || !strings.Contains(textContent.Text, "PERMISSION_DENIED") {
		t.Errorf("unexpected error content: %+v", errRes.Content)
	}
	if strings.Contains(textContent.Text, bearerToken) {
		t.Error("error response leaked bearer token")
	}
}

func TestRunGracefulShutdown(t *testing.T) {
	verifier, err := NewStaticTokenVerifier("shutdown-token")
	if err != nil {
		t.Fatalf("NewStaticTokenVerifier: %v", err)
	}
	h := newTestHandler(t, newMockGSCServer(t), verifier)

	ctx, cancel := context.WithCancel(t.Context())
	errCh := make(chan error, 1)
	go func() {
		errCh <- Run(ctx, "127.0.0.1:0", h, nil)
	}()

	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("Run returned error on shutdown: %v", err)
	}
}
