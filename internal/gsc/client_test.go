package gsc

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListSites(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/webmasters/v3/sites" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"siteEntry":[{"siteUrl":"https://www.alexghr.me/","permissionLevel":"siteRestrictedUser"}]}`)
	}))
	t.Cleanup(srv.Close)

	client, err := NewClient(srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	sites, err := client.ListSites(t.Context())
	if err != nil {
		t.Fatalf("ListSites: %v", err)
	}
	if len(sites) != 1 || sites[0].SiteURL != "https://www.alexghr.me/" {
		t.Fatalf("unexpected sites: %+v", sites)
	}
}

func TestListSitesEmptyNormalized(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)

	client, err := NewClient(srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	sites, err := client.ListSites(t.Context())
	if err != nil {
		t.Fatalf("ListSites: %v", err)
	}
	if sites == nil || len(sites) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", sites)
	}
}

func TestGetSiteEscapesPath(t *testing.T) {
	cases := []struct {
		siteURL  string
		wantPath string
	}{
		{
			siteURL:  "https://www.alexghr.me/",
			wantPath: "/webmasters/v3/sites/https:%2F%2Fwww.alexghr.me%2F",
		},
		{
			siteURL:  "sc-domain:alexghr.me",
			wantPath: "/webmasters/v3/sites/sc-domain:alexghr.me",
		},
	}

	for _, tc := range cases {
		t.Run(tc.siteURL, func(t *testing.T) {
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotPath = r.URL.EscapedPath()
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(Site{
					SiteURL:         tc.siteURL,
					PermissionLevel: "SITE_RESTRICTED_USER",
				})
			}))
			t.Cleanup(srv.Close)

			client, err := NewClient(srv.Client(), srv.URL)
			if err != nil {
				t.Fatalf("NewClient: %v", err)
			}
			site, err := client.GetSite(t.Context(), tc.siteURL)
			if err != nil {
				t.Fatalf("GetSite: %v", err)
			}
			if gotPath != tc.wantPath {
				t.Errorf("EscapedPath = %q, want %q", gotPath, tc.wantPath)
			}
			if site.SiteURL != tc.siteURL {
				t.Errorf("SiteURL = %q, want %q", site.SiteURL, tc.siteURL)
			}
		})
	}
}

func TestQuerySearchAnalytics(t *testing.T) {
	var gotPath string
	var gotBody SearchAnalyticsRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"rows": [{"keys":["nixos","https://www.alexghr.me/"],"clicks":12,"impressions":240,"ctr":0.05,"position":4.2}],
			"responseAggregationType": "BY_PAGE"
		}`)
	}))
	t.Cleanup(srv.Close)

	client, err := NewClient(srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	resp, err := client.QuerySearchAnalytics(t.Context(), "sc-domain:alexghr.me", SearchAnalyticsRequest{
		StartDate:       "2026-12-01",
		EndDate:         "2026-12-15",
		Dimensions:      []string{"query", "page"},
		Type:            "web",
		AggregationType: "byPage",
		RowLimit:        50,
		DataState:       "all",
		Scope:           "overall",
		DimensionFilterGroups: []DimensionFilterGroup{
			{
				GroupType: "and",
				Filters: []DimensionFilter{
					{Dimension: "query", Operator: "contains", Expression: "nix"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("QuerySearchAnalytics: %v", err)
	}
	if gotPath != "/webmasters/v3/sites/sc-domain:alexghr.me/searchAnalytics/query" {
		t.Errorf("path = %q", gotPath)
	}
	if len(gotBody.Dimensions) != 2 || gotBody.Dimensions[0] != "QUERY" || gotBody.Dimensions[1] != "PAGE" {
		t.Errorf("normalized dimensions = %#v", gotBody.Dimensions)
	}
	if gotBody.Type != "WEB" || gotBody.AggregationType != "BY_PAGE" || gotBody.DataState != "ALL" || gotBody.Scope != "OVERALL" {
		t.Errorf("normalized fields = %+v", gotBody)
	}
	if len(resp.Rows) != 1 || resp.Rows[0].Clicks != 12 {
		t.Errorf("unexpected response: %+v", resp)
	}
}

func TestQuerySearchAnalyticsValidation(t *testing.T) {
	client, err := NewClient(http.DefaultClient, "https://searchconsole.googleapis.com")
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	cases := []struct {
		name    string
		siteURL string
		req     SearchAnalyticsRequest
		wantErr string
	}{
		{
			name:    "invalid siteUrl",
			siteURL: "example.com",
			req:     SearchAnalyticsRequest{StartDate: "2026-12-01", EndDate: "2026-12-02"},
			wantErr: "invalid siteUrl",
		},
		{
			name:    "bad startDate",
			siteURL: "sc-domain:alexghr.me",
			req:     SearchAnalyticsRequest{StartDate: "2026/12/01", EndDate: "2026-12-02"},
			wantErr: "invalid startDate",
		},
		{
			name:    "endDate before startDate",
			siteURL: "sc-domain:alexghr.me",
			req:     SearchAnalyticsRequest{StartDate: "2026-12-10", EndDate: "2026-12-01"},
			wantErr: "on or after",
		},
		{
			name:    "rowLimit above max",
			siteURL: "sc-domain:alexghr.me",
			req:     SearchAnalyticsRequest{StartDate: "2026-12-01", EndDate: "2026-12-02", RowLimit: 25001},
			wantErr: "rowLimit",
		},
		{
			name:    "negative startRow",
			siteURL: "sc-domain:alexghr.me",
			req:     SearchAnalyticsRequest{StartDate: "2026-12-01", EndDate: "2026-12-02", StartRow: -1},
			wantErr: "startRow",
		},
		{
			name:    "hour dimension without hourly_all",
			siteURL: "sc-domain:alexghr.me",
			req:     SearchAnalyticsRequest{StartDate: "2026-12-01", EndDate: "2026-12-02", Dimensions: []string{"hour"}},
			wantErr: "HOURLY_ALL",
		},
		{
			name:    "invalid filter operator",
			siteURL: "sc-domain:alexghr.me",
			req: SearchAnalyticsRequest{
				StartDate: "2026-12-01",
				EndDate:   "2026-12-02",
				DimensionFilterGroups: []DimensionFilterGroup{
					{Filters: []DimensionFilter{{Dimension: "query", Operator: "like", Expression: "foo"}}},
				},
			},
			wantErr: "invalid operator",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.QuerySearchAnalytics(t.Context(), tc.siteURL, tc.req)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestSitemapsAndInspectURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/webmasters/v3/sites/https:%2F%2Fwww.alexghr.me%2F/sitemaps":
			if got := r.URL.Query().Get("sitemapIndex"); got != "https://www.alexghr.me/sitemap_index.xml" {
				t.Errorf("sitemapIndex query = %q", got)
			}
			_, _ = io.WriteString(w, `{"sitemap":[{"path":"https://www.alexghr.me/sitemap.xml","warnings":"0","errors":"0"}]}`)
		case r.Method == http.MethodGet && r.URL.EscapedPath() == "/webmasters/v3/sites/https:%2F%2Fwww.alexghr.me%2F/sitemaps/https:%2F%2Fwww.alexghr.me%2Fsitemap.xml":
			_, _ = io.WriteString(w, `{"path":"https://www.alexghr.me/sitemap.xml","contents":[{"type":"WEB","submitted":"42"}]}`)
		case r.Method == http.MethodPost && r.URL.EscapedPath() == "/v1/urlInspection/index:inspect":
			_, _ = io.WriteString(w, `{"inspectionResult":{"inspectionResultLink":"https://search.google.com/inspect","indexStatusResult":{"verdict":"PASS","coverageState":"Submitted and indexed"}}}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.EscapedPath())
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client, err := NewClient(srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	sitemaps, err := client.ListSitemaps(t.Context(), "https://www.alexghr.me/", "https://www.alexghr.me/sitemap_index.xml")
	if err != nil {
		t.Fatalf("ListSitemaps: %v", err)
	}
	if len(sitemaps) != 1 || sitemaps[0].Path != "https://www.alexghr.me/sitemap.xml" {
		t.Fatalf("unexpected sitemaps: %+v", sitemaps)
	}

	sm, err := client.GetSitemap(t.Context(), "https://www.alexghr.me/", "https://www.alexghr.me/sitemap.xml")
	if err != nil {
		t.Fatalf("GetSitemap: %v", err)
	}
	if len(sm.Contents) != 1 || sm.Contents[0].Submitted != "42" {
		t.Fatalf("unexpected sitemap: %+v", sm)
	}

	inspected, err := client.InspectURL(t.Context(), InspectURLRequest{
		SiteURL:       "https://www.alexghr.me/",
		InspectionURL: "https://www.alexghr.me/posts/test",
		LanguageCode:  "en-US",
	})
	if err != nil {
		t.Fatalf("InspectURL: %v", err)
	}
	if inspected.InspectionResult.IndexStatusResult == nil || inspected.InspectionResult.IndexStatusResult.Verdict != "PASS" {
		t.Fatalf("unexpected inspection result: %+v", inspected)
	}
}

func TestGoogleAPIErrorDecoding(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error":{"code":403,"message":"User does not have sufficient permission for site 'sc-domain:example.com'.","status":"PERMISSION_DENIED"}}`)
	}))
	t.Cleanup(srv.Close)

	client, err := NewClient(srv.Client(), srv.URL)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}

	_, err = client.GetSite(t.Context(), "sc-domain:example.com")
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.StatusCode != http.StatusForbidden || apiErr.Status != "PERMISSION_DENIED" {
		t.Errorf("unexpected APIError: %+v", apiErr)
	}
	if !strings.Contains(apiErr.Error(), "PERMISSION_DENIED") {
		t.Errorf("Error() = %q", apiErr.Error())
	}
}
