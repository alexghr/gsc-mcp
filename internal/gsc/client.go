// Package gsc implements a read-only REST client for the Google Search Console API v1.
package gsc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the official Google Search Console API root URL.
	DefaultBaseURL = "https://searchconsole.googleapis.com"

	defaultHTTPTimeout   = 60 * time.Second
	maxResponseBodyBytes = 32 << 20 // 32 MiB (accommodates 25,000 analytics rows)
	maxErrorBodyBytes    = 64 << 10 // 64 KiB
	maxRowLimit          = 25000
)

// Client calls the read-only Google Search Console REST endpoints.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient creates a GSC REST client. If baseURL is empty, DefaultBaseURL is used.
// If httpClient is nil, a default http.Client with a 60s timeout is used.
func NewClient(httpClient *http.Client, baseURL string) (*Client, error) {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid GSC base URL %q", baseURL)
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: defaultHTTPTimeout}
	}
	return &Client{
		baseURL:    strings.TrimRight(u.String(), "/"),
		httpClient: httpClient,
	}, nil
}

// APIError represents an error response returned by the Google Search Console API.
type APIError struct {
	StatusCode int
	Status     string
	Message    string
}

func (e *APIError) Error() string {
	if e.Status != "" && e.Message != "" {
		return fmt.Sprintf("Google Search Console API error (%d %s): %s", e.StatusCode, e.Status, e.Message)
	}
	if e.Message != "" {
		return fmt.Sprintf("Google Search Console API error (%d): %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("Google Search Console API error (%d)", e.StatusCode)
}

type googleErrorEnvelope struct {
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

// Site describes a verified or accessible Google Search Console property.
type Site struct {
	SiteURL         string `json:"siteUrl"`
	PermissionLevel string `json:"permissionLevel"`
}

type sitesListResponse struct {
	SiteEntry []Site `json:"siteEntry"`
}

// ListSites returns all Search Console properties accessible to the authenticated credentials.
func (c *Client) ListSites(ctx context.Context) ([]Site, error) {
	var resp sitesListResponse
	if err := c.doJSON(ctx, http.MethodGet, "/webmasters/v3/sites", nil, nil, &resp); err != nil {
		return nil, err
	}
	if resp.SiteEntry == nil {
		return []Site{}, nil
	}
	return resp.SiteEntry, nil
}

// GetSite returns metadata and permission level for a single Search Console property.
func (c *Client) GetSite(ctx context.Context, siteURL string) (*Site, error) {
	siteURL, err := validateSiteURL(siteURL)
	if err != nil {
		return nil, err
	}
	var site Site
	path := "/webmasters/v3/sites/" + url.PathEscape(siteURL)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &site); err != nil {
		return nil, err
	}
	return &site, nil
}

// DimensionFilterGroup combines dimension filters for Search Analytics queries.
type DimensionFilterGroup struct {
	GroupType string            `json:"groupType,omitempty" jsonschema:"Logical operator combining filters in this group (currently 'and')."`
	Filters   []DimensionFilter `json:"filters,omitempty" jsonschema:"List of dimension filters to apply."`
}

// DimensionFilter filters Search Analytics rows by a single dimension expression.
type DimensionFilter struct {
	Dimension  string `json:"dimension" jsonschema:"Dimension to filter: query, page, country, device, searchAppearance, or brandedClassification."`
	Operator   string `json:"operator,omitempty" jsonschema:"Match operator: equals, notEquals, contains, notContains, includingRegex, or excludingRegex (default: equals)."`
	Expression string `json:"expression" jsonschema:"Value or RE2 regex expression to match against."`
}

// SearchAnalyticsRequest defines parameters for searchanalytics.query.
type SearchAnalyticsRequest struct {
	StartDate             string                 `json:"startDate"`
	EndDate               string                 `json:"endDate"`
	Dimensions            []string               `json:"dimensions,omitempty"`
	Type                  string                 `json:"type,omitempty"`
	DimensionFilterGroups []DimensionFilterGroup `json:"dimensionFilterGroups,omitempty"`
	AggregationType       string                 `json:"aggregationType,omitempty"`
	RowLimit              int                    `json:"rowLimit,omitempty"`
	StartRow              int                    `json:"startRow,omitempty"`
	DataState             string                 `json:"dataState,omitempty"`
	Scope                 string                 `json:"scope,omitempty"`
}

// SearchAnalyticsRow holds aggregated metrics for a single dimension key tuple.
type SearchAnalyticsRow struct {
	Keys        []string `json:"keys,omitempty"`
	Clicks      float64  `json:"clicks"`
	Impressions float64  `json:"impressions"`
	CTR         float64  `json:"ctr"`
	Position    float64  `json:"position"`
}

// SearchAnalyticsResponse holds the result of a Search Analytics query.
type SearchAnalyticsResponse struct {
	Rows                    []SearchAnalyticsRow `json:"rows"`
	ResponseAggregationType string               `json:"responseAggregationType,omitempty"`
	Metadata                map[string]any       `json:"metadata,omitempty"`
}

// QuerySearchAnalytics runs a read-only Search Analytics query for siteURL.
func (c *Client) QuerySearchAnalytics(ctx context.Context, siteURL string, req SearchAnalyticsRequest) (*SearchAnalyticsResponse, error) {
	siteURL, err := validateSiteURL(siteURL)
	if err != nil {
		return nil, err
	}
	normalized, err := validateSearchAnalyticsRequest(req)
	if err != nil {
		return nil, err
	}

	var resp SearchAnalyticsResponse
	path := "/webmasters/v3/sites/" + url.PathEscape(siteURL) + "/searchAnalytics/query"
	if err := c.doJSON(ctx, http.MethodPost, path, nil, normalized, &resp); err != nil {
		return nil, err
	}
	if resp.Rows == nil {
		resp.Rows = []SearchAnalyticsRow{}
	}
	return &resp, nil
}

// SitemapContent describes URL counts for a content type within a sitemap.
type SitemapContent struct {
	Type      string `json:"type,omitempty"`
	Submitted string `json:"submitted,omitempty"`
	Indexed   string `json:"indexed,omitempty"`
}

// Sitemap describes a sitemap submitted to Google Search Console.
type Sitemap struct {
	Path            string           `json:"path"`
	LastSubmitted   string           `json:"lastSubmitted,omitempty"`
	IsPending       bool             `json:"isPending"`
	IsSitemapsIndex bool             `json:"isSitemapsIndex"`
	Type            string           `json:"type,omitempty"`
	LastDownloaded  string           `json:"lastDownloaded,omitempty"`
	Warnings        string           `json:"warnings,omitempty"`
	Errors          string           `json:"errors,omitempty"`
	Contents        []SitemapContent `json:"contents,omitempty"`
}

type sitemapsListResponse struct {
	Sitemap []Sitemap `json:"sitemap"`
}

// ListSitemaps lists sitemaps submitted for siteURL. If sitemapIndex is
// non-empty, only child sitemaps under that sitemap index are returned.
func (c *Client) ListSitemaps(ctx context.Context, siteURL, sitemapIndex string) ([]Sitemap, error) {
	siteURL, err := validateSiteURL(siteURL)
	if err != nil {
		return nil, err
	}
	var query url.Values
	if strings.TrimSpace(sitemapIndex) != "" {
		sitemapIndex, err = validateHTTPURL("sitemapIndex", sitemapIndex)
		if err != nil {
			return nil, err
		}
		query = url.Values{"sitemapIndex": {sitemapIndex}}
	}

	var resp sitemapsListResponse
	path := "/webmasters/v3/sites/" + url.PathEscape(siteURL) + "/sitemaps"
	if err := c.doJSON(ctx, http.MethodGet, path, query, nil, &resp); err != nil {
		return nil, err
	}
	if resp.Sitemap == nil {
		return []Sitemap{}, nil
	}
	return resp.Sitemap, nil
}

// GetSitemap returns detailed status for a single sitemap URL.
func (c *Client) GetSitemap(ctx context.Context, siteURL, feedpath string) (*Sitemap, error) {
	siteURL, err := validateSiteURL(siteURL)
	if err != nil {
		return nil, err
	}
	feedpath, err = validateHTTPURL("feedpath", feedpath)
	if err != nil {
		return nil, err
	}

	var sitemap Sitemap
	path := "/webmasters/v3/sites/" + url.PathEscape(siteURL) + "/sitemaps/" + url.PathEscape(feedpath)
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &sitemap); err != nil {
		return nil, err
	}
	return &sitemap, nil
}

// InspectURLRequest defines parameters for urlInspection.index.inspect.
type InspectURLRequest struct {
	InspectionURL string `json:"inspectionUrl"`
	SiteURL       string `json:"siteUrl"`
	LanguageCode  string `json:"languageCode,omitempty"`
}

// IndexStatusResult describes the index coverage status of an inspected URL.
type IndexStatusResult struct {
	Verdict         string   `json:"verdict,omitempty"`
	CoverageState   string   `json:"coverageState,omitempty"`
	RobotsTxtState  string   `json:"robotsTxtState,omitempty"`
	IndexingState   string   `json:"indexingState,omitempty"`
	LastCrawlTime   string   `json:"lastCrawlTime,omitempty"`
	PageFetchState  string   `json:"pageFetchState,omitempty"`
	GoogleCanonical string   `json:"googleCanonical,omitempty"`
	UserCanonical   string   `json:"userCanonical,omitempty"`
	Sitemap         []string `json:"sitemap,omitempty"`
	ReferringURLs   []string `json:"referringUrls,omitempty"`
	CrawledAs       string   `json:"crawledAs,omitempty"`
}

// URLInspectionResult holds all sections returned by the URL Inspection API.
type URLInspectionResult struct {
	InspectionResultLink  string             `json:"inspectionResultLink,omitempty"`
	IndexStatusResult     *IndexStatusResult `json:"indexStatusResult,omitempty"`
	AMPResult             map[string]any     `json:"ampResult,omitempty"`
	MobileUsabilityResult map[string]any     `json:"mobileUsabilityResult,omitempty"`
	RichResultsResult     map[string]any     `json:"richResultsResult,omitempty"`
}

// InspectURLResponse is the top-level response from urlInspection.index.inspect.
type InspectURLResponse struct {
	InspectionResult URLInspectionResult `json:"inspectionResult"`
}

// InspectURL inspects the Google index status of req.InspectionURL under req.SiteURL.
func (c *Client) InspectURL(ctx context.Context, req InspectURLRequest) (*InspectURLResponse, error) {
	siteURL, err := validateSiteURL(req.SiteURL)
	if err != nil {
		return nil, err
	}
	inspectionURL, err := validateHTTPURL("inspectionUrl", req.InspectionURL)
	if err != nil {
		return nil, err
	}

	payload := InspectURLRequest{
		SiteURL:       siteURL,
		InspectionURL: inspectionURL,
		LanguageCode:  strings.TrimSpace(req.LanguageCode),
	}

	var resp InspectURLResponse
	if err := c.doJSON(ctx, http.MethodPost, "/v1/urlInspection/index:inspect", nil, payload, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) doJSON(ctx context.Context, method, escapedPath string, query url.Values, reqBody, dst any) error {
	rawURL := c.baseURL + escapedPath
	if len(query) > 0 {
		rawURL += "?" + query.Encode()
	}

	var body io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("call Google Search Console API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeAPIError(resp)
	}

	limited := io.LimitReader(resp.Body, maxResponseBodyBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return fmt.Errorf("read Google Search Console API response: %w", err)
	}
	if int64(len(data)) > maxResponseBodyBytes {
		return fmt.Errorf("search console API response exceeded %d bytes", maxResponseBodyBytes)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode Google Search Console API response: %w", err)
	}
	return nil
}

func decodeAPIError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	var env googleErrorEnvelope
	if json.Unmarshal(raw, &env) == nil && env.Error != nil {
		return &APIError{
			StatusCode: resp.StatusCode,
			Status:     env.Error.Status,
			Message:    env.Error.Message,
		}
	}
	msg := strings.TrimSpace(string(raw))
	if msg == "" {
		msg = http.StatusText(resp.StatusCode)
	}
	return &APIError{
		StatusCode: resp.StatusCode,
		Message:    msg,
	}
}

func validateSiteURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("siteUrl is required")
	}
	if domain, ok := strings.CutPrefix(s, "sc-domain:"); ok {
		if domain == "" || strings.ContainsAny(domain, " \t\r\n/") {
			return "", fmt.Errorf("invalid domain property siteUrl %q", raw)
		}
		return s, nil
	}
	return validateHTTPURL("siteUrl", s)
}

func validateHTTPURL(field, raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%s is required", field)
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid %s %q: must be an http or https URL", field, raw)
	}
	return s, nil
}

func validateDate(field, raw string) (string, time.Time, error) {
	s := strings.TrimSpace(raw)
	if len(s) != 10 {
		return "", time.Time{}, fmt.Errorf("invalid %s %q: expected YYYY-MM-DD", field, raw)
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("invalid %s %q: expected YYYY-MM-DD", field, raw)
	}
	return s, t, nil
}

var allowedDimensions = map[string]string{
	"date":                   "DATE",
	"query":                  "QUERY",
	"page":                   "PAGE",
	"country":                "COUNTRY",
	"device":                 "DEVICE",
	"searchappearance":       "SEARCH_APPEARANCE",
	"search_appearance":      "SEARCH_APPEARANCE",
	"hour":                   "HOUR",
	"brandedclassification":  "BRANDED_CLASSIFICATION",
	"branded_classification": "BRANDED_CLASSIFICATION",
}

var allowedFilterDimensions = map[string]string{
	"query":                  "QUERY",
	"page":                   "PAGE",
	"country":                "COUNTRY",
	"device":                 "DEVICE",
	"searchappearance":       "SEARCH_APPEARANCE",
	"search_appearance":      "SEARCH_APPEARANCE",
	"brandedclassification":  "BRANDED_CLASSIFICATION",
	"branded_classification": "BRANDED_CLASSIFICATION",
}

var allowedFilterOperators = map[string]string{
	"equals":          "EQUALS",
	"notequals":       "NOT_EQUALS",
	"not_equals":      "NOT_EQUALS",
	"contains":        "CONTAINS",
	"notcontains":     "NOT_CONTAINS",
	"not_contains":    "NOT_CONTAINS",
	"includingregex":  "INCLUDING_REGEX",
	"including_regex": "INCLUDING_REGEX",
	"excludingregex":  "EXCLUDING_REGEX",
	"excluding_regex": "EXCLUDING_REGEX",
}

var allowedSearchTypes = map[string]string{
	"web":            "WEB",
	"image":          "IMAGE",
	"video":          "VIDEO",
	"news":           "NEWS",
	"discover":       "DISCOVER",
	"googlenews":     "GOOGLE_NEWS",
	"google_news":    "GOOGLE_NEWS",
	"webmultimodal":  "WEB_MULTIMODAL",
	"web_multimodal": "WEB_MULTIMODAL",
}

var allowedAggregationTypes = map[string]string{
	"auto":                   "AUTO",
	"byproperty":             "BY_PROPERTY",
	"by_property":            "BY_PROPERTY",
	"bypage":                 "BY_PAGE",
	"by_page":                "BY_PAGE",
	"bynewsshowcasepanel":    "BY_NEWS_SHOWCASE_PANEL",
	"by_news_showcase_panel": "BY_NEWS_SHOWCASE_PANEL",
}

var allowedDataStates = map[string]string{
	"final":      "FINAL",
	"all":        "ALL",
	"hourlyall":  "HOURLY_ALL",
	"hourly_all": "HOURLY_ALL",
}

var allowedScopes = map[string]string{
	"overall":       "OVERALL",
	"generativeai":  "GENERATIVE_AI",
	"generative_ai": "GENERATIVE_AI",
}

func validateSearchAnalyticsRequest(req SearchAnalyticsRequest) (SearchAnalyticsRequest, error) {
	startStr, startTime, err := validateDate("startDate", req.StartDate)
	if err != nil {
		return SearchAnalyticsRequest{}, err
	}
	endStr, endTime, err := validateDate("endDate", req.EndDate)
	if err != nil {
		return SearchAnalyticsRequest{}, err
	}
	if endTime.Before(startTime) {
		return SearchAnalyticsRequest{}, fmt.Errorf("endDate %q must be on or after startDate %q", endStr, startStr)
	}

	if req.RowLimit < 0 || req.RowLimit > maxRowLimit {
		return SearchAnalyticsRequest{}, fmt.Errorf("rowLimit %d out of range (1..%d)", req.RowLimit, maxRowLimit)
	}
	if req.StartRow < 0 {
		return SearchAnalyticsRequest{}, fmt.Errorf("startRow %d must be non-negative", req.StartRow)
	}

	out := SearchAnalyticsRequest{
		StartDate: startStr,
		EndDate:   endStr,
		RowLimit:  req.RowLimit,
		StartRow:  req.StartRow,
	}

	hasHour := false
	if len(req.Dimensions) > 0 {
		out.Dimensions = make([]string, 0, len(req.Dimensions))
		for _, raw := range req.Dimensions {
			canon, ok := allowedDimensions[strings.ToLower(strings.TrimSpace(raw))]
			if !ok {
				return SearchAnalyticsRequest{}, fmt.Errorf("invalid dimension %q", raw)
			}
			if canon == "HOUR" {
				hasHour = true
			}
			out.Dimensions = append(out.Dimensions, canon)
		}
	}

	if strings.TrimSpace(req.Type) != "" {
		canon, ok := allowedSearchTypes[strings.ToLower(strings.TrimSpace(req.Type))]
		if !ok {
			return SearchAnalyticsRequest{}, fmt.Errorf("invalid search type %q", req.Type)
		}
		out.Type = canon
	}

	if strings.TrimSpace(req.AggregationType) != "" {
		canon, ok := allowedAggregationTypes[strings.ToLower(strings.TrimSpace(req.AggregationType))]
		if !ok {
			return SearchAnalyticsRequest{}, fmt.Errorf("invalid aggregationType %q", req.AggregationType)
		}
		out.AggregationType = canon
	}

	if strings.TrimSpace(req.DataState) != "" {
		canon, ok := allowedDataStates[strings.ToLower(strings.TrimSpace(req.DataState))]
		if !ok {
			return SearchAnalyticsRequest{}, fmt.Errorf("invalid dataState %q", req.DataState)
		}
		out.DataState = canon
	}

	if hasHour && out.DataState != "HOURLY_ALL" {
		return SearchAnalyticsRequest{}, errors.New("dimension HOUR requires dataState HOURLY_ALL")
	}

	if strings.TrimSpace(req.Scope) != "" {
		canon, ok := allowedScopes[strings.ToLower(strings.TrimSpace(req.Scope))]
		if !ok {
			return SearchAnalyticsRequest{}, fmt.Errorf("invalid scope %q", req.Scope)
		}
		out.Scope = canon
	}

	if len(req.DimensionFilterGroups) > 0 {
		out.DimensionFilterGroups = make([]DimensionFilterGroup, 0, len(req.DimensionFilterGroups))
		for i, group := range req.DimensionFilterGroups {
			normGroup := DimensionFilterGroup{}
			if strings.TrimSpace(group.GroupType) != "" {
				if !strings.EqualFold(strings.TrimSpace(group.GroupType), "and") {
					return SearchAnalyticsRequest{}, fmt.Errorf("dimensionFilterGroups[%d]: invalid groupType %q (only \"and\" is supported)", i, group.GroupType)
				}
				normGroup.GroupType = "AND"
			}
			for j, f := range group.Filters {
				dim, ok := allowedFilterDimensions[strings.ToLower(strings.TrimSpace(f.Dimension))]
				if !ok {
					return SearchAnalyticsRequest{}, fmt.Errorf("dimensionFilterGroups[%d].filters[%d]: invalid dimension %q", i, j, f.Dimension)
				}
				op := "EQUALS"
				if strings.TrimSpace(f.Operator) != "" {
					var opOK bool
					op, opOK = allowedFilterOperators[strings.ToLower(strings.TrimSpace(f.Operator))]
					if !opOK {
						return SearchAnalyticsRequest{}, fmt.Errorf("dimensionFilterGroups[%d].filters[%d]: invalid operator %q", i, j, f.Operator)
					}
				}
				if f.Expression == "" {
					return SearchAnalyticsRequest{}, fmt.Errorf("dimensionFilterGroups[%d].filters[%d]: expression is required", i, j)
				}
				normGroup.Filters = append(normGroup.Filters, DimensionFilter{
					Dimension:  dim,
					Operator:   op,
					Expression: f.Expression,
				})
			}
			out.DimensionFilterGroups = append(out.DimensionFilterGroups, normGroup)
		}
	}

	return out, nil
}
