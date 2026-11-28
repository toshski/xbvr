package mcp

import (
	"context"
	"fmt"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/models"
)

// FilterData mirrors api.ResponseGetFilters (same fields, same order, no tags)
// so the wiring code can convert directly: mcp.FilterData(apiResp).
type FilterData struct {
	Cast          []string
	Tags          []string
	Sites         []string
	ReleaseMonths []string
	Volumes       []models.Volume
	Attributes    []string
	Cuepoints     []string
}

// FiltersLister is the seam to the existing filter-building code.
type FiltersLister func(ctx context.Context) (FilterData, error)

// FilterOutput is what the tool returns. Key names match the list_scenes
// arguments where possible, so values can be passed straight back.
type FilterOutput struct {
	Cast          []string         `json:"cast"`
	Tags          []string         `json:"tags"`
	Sites         []string         `json:"sites"`
	ReleaseMonths []string         `json:"release_month"`
	Volumes       []map[string]any `json:"volumes"`
	Attributes    []string         `json:"attributes"`
	Cuepoints     []string         `json:"cuepoints"`
}

func registerFilterTools(s *sdk.Server, d Deps) {
	if d.GetFilters == nil {
		return
	}
	sdk.AddTool(s, &sdk.Tool{
		Name: "get_scene_filters",
		Description: "Gets the list of cast, tag, site, release_month, and attributes to search scenes. " +
			"Values can be passed to the matching list_scenes arguments (volumes give the volume id).",
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, // VERIFY field name
	}, getSceneFiltersHandler(d))
}

// No parameters: struct{} should reflect to an empty object schema (VERIFY in tools/list).
func getSceneFiltersHandler(d Deps) func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, FilterOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, FilterOutput, error) {
		f, err := d.GetFilters(ctx)
		if err != nil {
			return nil, FilterOutput{}, fmt.Errorf("get filters: %w", err)
		}

		volFields, err := volumeProj.Resolve(nil) // defaults
		if err != nil {
			return nil, FilterOutput{}, err
		}

		return nil, FilterOutput{
			Cast:          nonNil(f.Cast),
			Tags:          nonNil(f.Tags),
			Sites:         nonNil(f.Sites),
			ReleaseMonths: nonNil(f.ReleaseMonths),
			Volumes:       volumeProj.ProjectAll(f.Volumes, volFields),
			Attributes:    nonNil(f.Attributes),
			Cuepoints:     nonNil(f.Cuepoints),
		}, nil
	}
}

// nonNil makes nil slices marshal as [] instead of null, which would fail
// output-schema validation (the schema says "array").
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
