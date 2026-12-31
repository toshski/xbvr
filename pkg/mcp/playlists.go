package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/models"
)

// ---- Registration ----

func registerPlaylistTools(s *sdk.Server, d Deps) {

	if d.ListPlaylists != nil {
		addTool(s, d, &sdk.Tool{
			Name: "list_playlists",
			Description: "List of playlists/Saved Searches for selecting actors and scenes. These are user defined filters and attributes to use." +
				" Use `fields` to limit output. Available fields: " + strings.Join(playlistProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listPlaylistHandler(d))
	}
}

type PlaylistType string

const (
	PlaylistTypeActor PlaylistType = "actor"
	PlaylistTypeScene PlaylistType = "scene"
)

type PlaylistLister func(ctx context.Context, playlisttype string) (playlists []models.Playlist, err error)
type ListPlaylistInput struct {
	Fields       []string     `json:"fields,omitempty" jsonschema:"Fields to return per playlist. Defaults to a small set. id is always included."`
	PlaylistType PlaylistType `json:"playlistType,omitempty" jsonschema:"scene or actor, default scene"`
}

// ---- Handlers ----
func listPlaylistHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListPlaylistInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListPlaylistInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := playlistProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, err
		}

		playlistLists, err := d.ListPlaylists(ctx, string(in.PlaylistType))
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list playlists: %w", err)
		}
		out := ListOutput{
			Total: len(playlistLists),
			Items: playlistProj.ProjectAll(playlistLists, fields),
		}
		return nil, out, nil // SDK fills in text + structured content from out
	}
}
