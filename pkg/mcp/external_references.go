package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/models"
)

// ---- Registration ----

func registerExternalReferenceTools(s *sdk.Server, d Deps) {

	if d.ListActorExternalReferences != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "list_actor_external_references",
			Description: "List of external references for an actor, typically stashdb but can be other sites. Use `fields` to limit output. Available fields: " + strings.Join(ext.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listActorExtRefHandler(d))
	}
}

type ActorExternalReferencesLister func(ctx context.Context, actorId uint) (links []models.ExternalReferenceLink, err error)
type ListActorExternalReferencesInput struct {
	Fields                  []string `json:"fields,omitempty" jsonschema:"Fields to return per playlist. Defaults to a small set. id is always included."`
	ActorId                 uint     `json:"actorId" jsonschema:"Actor row Id"`
	ExternalReferenceSource string   `json:"playlistType,omitempty" jsonschema:"Source of external reference, 'stashdb performer' or '<studioname> scrape', eg 'slr scrape', '18vr scrape' "`
}

// ---- Handlers ----

func listActorExtRefHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListActorExternalReferencesInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListActorExternalReferencesInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := externalReferenceLinkProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, err
		}

		externalRefLinks, err := d.ListActorExternalReferences(ctx, in.ActorId)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list actor external references: %w", err)
		}
		out := ListOutput{
			Total: len(externalRefLinks),
			Items: externalReferenceLinkProj.ProjectAll(externalRefLinks, fields),
		}
		return nil, out, nil
	}
}
