package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/markphelps/optional" // VERIFY: import path used in go.mod
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/api"
	"github.com/xbapps/xbvr/pkg/models"
)

const (
	defaultLimit = 99999
	maxLimit     = 99999
)

// SceneLister is the seam to the existing scene query code.
type SceneLister func(ctx context.Context, req models.RequestSceneList) (total int, scenes []models.Scene, err error)

// ---- Tool input / output ----

type ListScenesInput struct {
	Limit            *int     `json:"limit,omitempty" jsonschema:"Max scenes to return (default 99999, max 99999)"`
	Offset           *int     `json:"offset,omitempty" jsonschema:"Number of scenes to skip, for paging"`
	Fields           []string `json:"fields,omitempty" jsonschema:"Fields to return per scene. Defaults to a small set. id is always included."`
	DlState          string   `json:"dl_state,omitempty" jsonschema:"Download state filter"` // TODO: enumerate real values
	IsAvailable      *bool    `json:"is_available,omitempty" jsonschema:"Only scenes with a matched file"`
	IsAccessible     *bool    `json:"is_accessible,omitempty" jsonschema:"Only scenes whose file is currently reachable"`
	IsWatched        *bool    `json:"is_watched,omitempty" jsonschema:"Filter by watched state"`
	Lists            []string `json:"lists,omitempty" jsonschema:"List names, e.g. favourite, watchlist"` // TODO: confirm values
	Sites            []string `json:"sites,omitempty" jsonschema:"Site names"`
	Tags             []string `json:"tags,omitempty" jsonschema:"Tag names"`
	Cast             []string `json:"cast,omitempty" jsonschema:"Actor names"`
	Cuepoint         []string `json:"cuepoint,omitempty" jsonschema:"Cuepoint filters"`
	Attributes       []string `json:"attributes,omitempty" jsonschema:"Attribute filters"`
	Volume           *int     `json:"volume,omitempty" jsonschema:"Volume ID"`
	ReleaseMonth     string   `json:"release_month,omitempty" jsonschema:"Release month, YYYY-MM"`
	Sort             string   `json:"sort,omitempty" jsonschema:"Sort order"` // TODO: enumerate real values
	FilterSQL        string   `json:"filterSql,omitempty" jsonschema:"additional user supplied sql filter, exclude the where literal"`
	DateReleasedFrom string   `json:"dateReleasedFrom,omitempty" jsonschema:"Date Scenes Released From"`
	DateReleasedTo   string   `json:"dateReleasedTo,omitempty" jsonschema:"Date Scenes Released Until"`
	DateCreatedFrom  string   `json:"dateCreatedFrom,omitempty" jsonschema:"Date Scenes Created From"`
	DatedCreatedTo   string   `json:"datedCreatedTo,omitempty" jsonschema:"Date Scenes Released Until"`
	DateUpdatedFrom  string   `json:"dateUpdatedFrom,omitempty" jsonschema:"Date Scenes Modified From"`
	DateUpdatedTo    string   `json:"dateUpdatedTo,omitempty" jsonschema:"Date Scenes Modified Until"`
}

// ListOutput is shared by all list-style tools.
type ListOutput struct {
	Total   int              `json:"total"`
	Offset  int              `json:"offset"`
	Limit   int              `json:"limit"`
	HasMore bool             `json:"has_more"`
	Items   []map[string]any `json:"items"`
}

// ---- Registration ----

func registerSceneTools(s *sdk.Server, d Deps) {
	if d.ListScenes == nil {
		return
	}
	sdk.AddTool(s, &sdk.Tool{
		Name: "list_scenes",
		Description: "List or search scenes in the XBVR library with optional filters and paging. " +
			"Use `fields` to limit output. Available fields: " + strings.Join(sceneProj.Names(), ", "),
		Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true}, // VERIFY field name
	}, listScenesHandler(d))

	// TODO: get_scene, list_actors, list_files (each with its own Projector)
}

// ---- Handler ----

func listScenesHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListScenesInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListScenesInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := sceneProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{}, err
		}

		limit, offset := clampPaging(in.Limit, in.Offset)

		total, scenes, err := d.ListScenes(ctx, toSceneRequest(in, limit, offset))
		if err != nil {
			return nil, ListOutput{}, fmt.Errorf("list scenes: %w", err)
		}

		out := ListOutput{
			Total:   total,
			Offset:  offset,
			Limit:   limit,
			HasMore: offset+len(scenes) < total,
			Items:   sceneProj.ProjectAll(scenes, fields),
		}
		return nil, out, nil // SDK fills in text + structured content from out
	}
}

func listSceneFilterHandler(d Deps) func(context.Context, *sdk.CallToolRequest) (*sdk.CallToolResult, api.ResponseGetFilters, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest) (*sdk.CallToolResult, api.ResponseGetFilters, error) {

		var out api.ResponseGetFilters
		return nil, out, nil // SDK fills in text + structured content from out
	}
}

// ---- Helpers ----

func clampPaging(limit, offset *int) (int, int) {
	l, o := defaultLimit, 0
	if limit != nil {
		l = *limit
	}
	if offset != nil {
		o = *offset
	}
	if l < 1 {
		l = defaultLimit
	}
	if l > maxLimit {
		l = maxLimit
	}
	if o < 0 {
		o = 0
	}
	return l, o
}

func toSceneRequest(in ListScenesInput, limit, offset int) models.RequestSceneList {
	r := models.RequestSceneList{
		Limit:            optional.NewInt(limit),
		Offset:           optional.NewInt(offset),
		DlState:          optStr(in.DlState),
		Released:         optStr(in.ReleaseMonth),
		Sort:             optStr(in.Sort),
		Lists:            optStrs(in.Lists),
		Sites:            optStrs(in.Sites),
		Tags:             optStrs(in.Tags),
		Cast:             optStrs(in.Cast),
		Cuepoint:         optStrs(in.Cuepoint),
		Attributes:       optStrs(in.Attributes),
		IsAvailable:      optBool(in.IsAvailable),
		IsAccessible:     optBool(in.IsAccessible),
		IsWatched:        optBool(in.IsWatched),
		FilterSQL:        optStr(in.FilterSQL),
		DateReleasedFrom: optStr(in.DateReleasedFrom),
		DateReleasedTo:   optStr(in.DateReleasedTo),
		DateCreatedFrom:  optStr(in.DateCreatedFrom),
		DatedCreatedTo:   optStr(in.DatedCreatedTo),
		DateModifiedFrom: optStr(in.DateUpdatedFrom),
		DateUpdatedTo:    optStr(in.DateUpdatedTo),
	}
	if in.Volume != nil {
		r.Volume = optional.NewInt(*in.Volume)
	}
	return r
}

func optStr(s string) optional.String {
	if s == "" {
		return optional.String{}
	}
	return optional.NewString(s)
}

func optStrs(in []string) []optional.String {
	if len(in) == 0 {
		return nil
	}
	out := make([]optional.String, 0, len(in))
	for _, s := range in {
		out = append(out, optional.NewString(s))
	}
	return out
}

func optBool(b *bool) optional.Bool {
	if b == nil {
		return optional.Bool{}
	}
	return optional.NewBool(*b)
}
