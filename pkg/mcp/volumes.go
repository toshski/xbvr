package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/models"
)

// ---- Registration ----

func registerVolumeTools(s *sdk.Server, d Deps) {

	if d.ListSites != nil {
		addTool(s, d, &sdk.Tool{
			Name: "list_volumes",
			Description: "List volumes in the XBVR library " +
				"Use `fields` to limit output. Available fields: " + strings.Join(volumeProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listVolumeHandler(d))
	}
}

// VolumeLister is the seam to the existing files query code.
type VolumeLister func(ctx context.Context) (total int, volumes []models.Volume, err error)
type ListVolumeInput struct {
	Fields []string `json:"fields,omitempty" jsonschema:"Fields to return per file. Defaults to a small set. id is always included."`
}

// ---- Handlers ----

func listVolumeHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListVolumeInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListVolumeInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := volumeProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, err
		}

		total, volumeList, err := d.ListVolumes(ctx)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list volumes: %w", err)
		}
		out := ListOutput{
			Total:   total,
			Offset:  0,
			Limit:   defaultLimit,
			HasMore: false,
			Items:   volumeProj.ProjectAll(volumeList, fields),
		}
		return nil, out, nil // SDK fills in text + structured content from out
	}
}
