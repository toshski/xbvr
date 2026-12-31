package mcp

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ---- Registration ----

func registerTaskTools(s *sdk.Server, d Deps) {
	if d.ScanVolumes != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "scan_volumes",
			Description: "Scan Volumes for new files, or scan a specific volume. Omit id to scan all volumes",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, scanVolumeHandler(d))
	}
	if d.ScrapSites != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "scrape_sites",
			Description: "run all or select a scraper. omit id to run all",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, scrapeSiteHandler(d))
	}
}

// VolumeScanner is the seam to the existing files query code.
type VolumeScanner func(ctx context.Context, id int) (err error)
type ScanVolumeInput struct {
	Id int `json:"id,omitempty" jsonschema:"internal volume db id"`
}

// ---- Handlers ----

func scanVolumeHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ScanVolumeInput) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ScanVolumeInput) (*sdk.CallToolResult, GenericResponse, error) {
		if in.Id > 0 {
			d.ScanVolumes(ctx, in.Id)
		} else {
			d.ScanVolumes(ctx, -1)
		}

		return nil, GenericResponse{Done: true, ResponseMsg: "Scan Request submitted"}, nil // SDK fills in text + structured content from out
	}
}

// SiteScraper is the seam to the existing files query code.
type SiteScraper func(ctx context.Context, id string) (err error)
type SiteScrapInput struct {
	Id string `json:"id,omitempty" jsonschema:"internal site/scraper db id"`
}

// ---- Handlers ----
func scrapeSiteHandler(d Deps) func(context.Context, *sdk.CallToolRequest, SiteScrapInput) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in SiteScrapInput) (*sdk.CallToolResult, GenericResponse, error) {
		d.ScrapSites(ctx, in.Id)
		return nil, GenericResponse{Done: true, ResponseMsg: "Scrape request submitted"}, nil // SDK fills in text + structured content from out
	}
}
