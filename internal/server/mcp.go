package server

import (
	"context"

	"forge.alexghr.me/codex/gsc-mcp/internal/gsc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type listSitesInput struct{}

type listSitesOutput struct {
	Sites []gsc.Site `json:"sites"`
}

type getSiteInput struct {
	SiteURL string `json:"siteUrl" jsonschema:"Search Console property URL, e.g. https://example.com/ or sc-domain:example.com."`
}

type querySearchAnalyticsInput struct {
	SiteURL               string                     `json:"siteUrl" jsonschema:"Search Console property URL, e.g. https://example.com/ or sc-domain:example.com."`
	StartDate             string                     `json:"startDate" jsonschema:"Start date in YYYY-MM-DD format (inclusive, Pacific Time)."`
	EndDate               string                     `json:"endDate" jsonschema:"End date in YYYY-MM-DD format (inclusive, Pacific Time)."`
	Dimensions            []string                   `json:"dimensions,omitempty" jsonschema:"Dimensions to group by: date, query, page, country, device, searchAppearance, hour, brandedClassification."`
	Type                  string                     `json:"type,omitempty" jsonschema:"Search type: web, image, video, news, discover, googleNews, or webMultimodal."`
	DimensionFilterGroups []gsc.DimensionFilterGroup `json:"dimensionFilterGroups,omitempty" jsonschema:"Optional dimension filter groups (all groups are ANDed together)."`
	AggregationType       string                     `json:"aggregationType,omitempty" jsonschema:"Aggregation mode: auto, byProperty, byPage, or byNewsShowcasePanel."`
	RowLimit              int                        `json:"rowLimit,omitempty" jsonschema:"Maximum rows to return (1 to 25000; default 1000)."`
	StartRow              int                        `json:"startRow,omitempty" jsonschema:"Zero-based pagination offset (default 0)."`
	DataState             string                     `json:"dataState,omitempty" jsonschema:"Data completeness: final, all, or hourly_all (required when grouping by hour)."`
	Scope                 string                     `json:"scope,omitempty" jsonschema:"Performance scope: overall or generative_ai."`
}

type listSitemapsInput struct {
	SiteURL      string `json:"siteUrl" jsonschema:"Search Console property URL, e.g. https://example.com/ or sc-domain:example.com."`
	SitemapIndex string `json:"sitemapIndex,omitempty" jsonschema:"Optional sitemap index URL to list child sitemaps from."`
}

type listSitemapsOutput struct {
	Sitemaps []gsc.Sitemap `json:"sitemaps"`
}

type getSitemapInput struct {
	SiteURL  string `json:"siteUrl" jsonschema:"Search Console property URL, e.g. https://example.com/ or sc-domain:example.com."`
	Feedpath string `json:"feedpath" jsonschema:"Full URL of the submitted sitemap."`
}

type inspectURLInput struct {
	SiteURL       string `json:"siteUrl" jsonschema:"Search Console property URL, e.g. https://example.com/ or sc-domain:example.com."`
	InspectionURL string `json:"inspectionUrl" jsonschema:"Full URL to inspect under the specified Search Console property."`
	LanguageCode  string `json:"languageCode,omitempty" jsonschema:"Optional BCP-47 language code for translated messages (e.g. en-US)."`
}

// NewMCPServer constructs the read-only Google Search Console MCP server.
func NewMCPServer(client *gsc.Client, version string) *mcp.Server {
	if version == "" {
		version = "dev"
	}

	srv := mcp.NewServer(
		&mcp.Implementation{
			Name:    "gsc-mcp",
			Version: version,
		},
		&mcp.ServerOptions{
			Capabilities: &mcp.ServerCapabilities{
				Tools: &mcp.ToolCapabilities{},
			},
		},
	)

	readOnly := func(title string) *mcp.ToolAnnotations {
		destructive := false
		openWorld := true
		return &mcp.ToolAnnotations{
			Title:           title,
			ReadOnlyHint:    true,
			DestructiveHint: &destructive,
			IdempotentHint:  true,
			OpenWorldHint:   &openWorld,
		}
	}

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_sites",
		Description: "List all Google Search Console properties accessible to the configured credentials.",
		Annotations: readOnly("List Search Console sites"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ listSitesInput) (*mcp.CallToolResult, listSitesOutput, error) {
		sites, err := client.ListSites(ctx)
		if err != nil {
			return nil, listSitesOutput{}, err
		}
		return nil, listSitesOutput{Sites: sites}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_site",
		Description: "Retrieve metadata and permission level for a Google Search Console property.",
		Annotations: readOnly("Get Search Console site"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getSiteInput) (*mcp.CallToolResult, gsc.Site, error) {
		site, err := client.GetSite(ctx, in.SiteURL)
		if err != nil {
			return nil, gsc.Site{}, err
		}
		return nil, *site, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "query_search_analytics",
		Description: "Query Google Search Console Search Analytics (clicks, impressions, CTR, position) for a property and date range.",
		Annotations: readOnly("Query Search Analytics"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in querySearchAnalyticsInput) (*mcp.CallToolResult, gsc.SearchAnalyticsResponse, error) {
		resp, err := client.QuerySearchAnalytics(ctx, in.SiteURL, gsc.SearchAnalyticsRequest{
			StartDate:             in.StartDate,
			EndDate:               in.EndDate,
			Dimensions:            in.Dimensions,
			Type:                  in.Type,
			DimensionFilterGroups: in.DimensionFilterGroups,
			AggregationType:       in.AggregationType,
			RowLimit:              in.RowLimit,
			StartRow:              in.StartRow,
			DataState:             in.DataState,
			Scope:                 in.Scope,
		})
		if err != nil {
			return nil, gsc.SearchAnalyticsResponse{}, err
		}
		return nil, *resp, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "list_sitemaps",
		Description: "List sitemaps submitted for a Google Search Console property.",
		Annotations: readOnly("List sitemaps"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listSitemapsInput) (*mcp.CallToolResult, listSitemapsOutput, error) {
		sitemaps, err := client.ListSitemaps(ctx, in.SiteURL, in.SitemapIndex)
		if err != nil {
			return nil, listSitemapsOutput{}, err
		}
		return nil, listSitemapsOutput{Sitemaps: sitemaps}, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "get_sitemap",
		Description: "Retrieve detailed status and URL counts for a single sitemap in Google Search Console.",
		Annotations: readOnly("Get sitemap"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in getSitemapInput) (*mcp.CallToolResult, gsc.Sitemap, error) {
		sitemap, err := client.GetSitemap(ctx, in.SiteURL, in.Feedpath)
		if err != nil {
			return nil, gsc.Sitemap{}, err
		}
		return nil, *sitemap, nil
	})

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "inspect_url",
		Description: "Inspect the Google index status, crawl state, canonicals, and rich results for a URL in a Search Console property.",
		Annotations: readOnly("Inspect URL"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in inspectURLInput) (*mcp.CallToolResult, gsc.InspectURLResponse, error) {
		resp, err := client.InspectURL(ctx, gsc.InspectURLRequest{
			SiteURL:       in.SiteURL,
			InspectionURL: in.InspectionURL,
			LanguageCode:  in.LanguageCode,
		})
		if err != nil {
			return nil, gsc.InspectURLResponse{}, err
		}
		return nil, *resp, nil
	})

	return srv
}
