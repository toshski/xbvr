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
			Description: "List of external references (external_reference_link rows) for an actor, typically stashdb but can be any source, e.g. another XBVR instance or a studio scrape. Use `fields` to limit output; `external_reference.*` gives the linked external_reference (url, and on request external_data). Available fields: " + strings.Join(externalReferenceLinkProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listActorExtRefHandler(d))
	}
	if d.ListSceneExternalReferences != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "list_scene_external_references",
			Description: "List of external references (external_reference_link rows) for a scene, typically stashdb but can be any source, e.g. another XBVR instance or a studio scrape. Use `fields` to limit output; `external_reference.*` gives the linked external_reference (url, and on request external_data). Available fields: " + strings.Join(externalReferenceLinkProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listSceneExtRefHandler(d))
	}
	if d.LookupStashDBExternalReferences != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "lookup_stashdb_external_references",
			Description: "Reverse lookup: given one or more StashDB references, find the XBVR scenes/actors/sites linked to them. Each entry in `references` is a single argument: either a stashdb.org URL (…/scenes/, …/performers/ or …/studios/) or a bare StashDB id. A bare id is checked against all three StashDB sources. Use `fields` to limit the returned link rows. Available fields: " + strings.Join(externalReferenceLinkProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, lookupStashDBExtRefHandler(d))
	}
	if d.UnlinkExternalReference != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "unlink_external_reference",
			Description: "Remove the external_reference_link between one XBVR row and one external reference. `internalTable` is 'actors' or 'scenes' with its row `internalDbId`. `reference` is a single argument: a stashdb.org URL or a bare external id; for a bare id, `externalSource` is required (e.g. 'stashdb scene', 'stashdb performer'). Only the link is deleted; the shared external_reference row is left in place.",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, unlinkExtRefHandler(d))
	}
	if d.LinkSceneToStashDB != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "link_scene_to_stashdb",
			Description: "Link an XBVR scene to a StashDB scene. `reference` is a single argument: a stashdb.org/scenes/ URL or a bare StashDB scene id. Fetches the scene from StashDB, creates/updates the external_reference and link, and also links/updates unlinked cast members matched to StashDB performers. Requires a StashDB API key.",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, linkSceneToStashDBHandler(d))
	}
	if d.LinkActorToStashDB != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "link_actor_to_stashdb",
			Description: "Link an XBVR actor to a StashDB performer. `reference` is a single argument: a stashdb.org/performers/ URL or a bare StashDB performer id. Refreshes the performer from StashDB and updates the XBVR actor from the performer data. Requires a StashDB API key.",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, linkActorToStashDBHandler(d))
	}
	if d.RefreshStashDBPerformer != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "refresh_stashdb_performer",
			Description: "Refresh one StashDB performer: re-fetches it from StashDB, updates the cached external_reference, and updates every XBVR actor linked to it. `reference` is a single argument: a stashdb.org/performers/ URL or a bare StashDB performer id. Requires a StashDB API key.",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, refreshStashDBPerformerHandler(d))
	}
}

type ActorExternalReferencesLister func(ctx context.Context, actorId uint, externalSource string) (links []models.ExternalReferenceLink, err error)
type SceneExternalReferencesLister func(ctx context.Context, sceneId uint, externalSource string) (links []models.ExternalReferenceLink, err error)
type StashDBExternalReferencesLookup func(ctx context.Context, externalSource string, externalId string) (links []models.ExternalReferenceLink, err error)
type ExternalReferenceUnlinker func(ctx context.Context, internalTable string, internalDbId uint, externalSource string, externalId string) (deleted int64, err error)
type StashDBSceneLinker func(ctx context.Context, sceneId string, stashdbId string) (scene models.Scene, err error)
type StashDBActorLinker func(ctx context.Context, actorId string, stashPerformerId string) (actor models.Actor, err error)
type StashDBPerformerRefresher func(ctx context.Context, performerId string) error

type ListActorExternalReferencesInput struct {
	Fields                  []string `json:"fields,omitempty" jsonschema:"Fields to return per external reference link. Defaults to a small set. id is always included."`
	ActorId                 uint     `json:"actorId" jsonschema:"Internal database id of the actor"`
	ExternalReferenceSource string   `json:"externalSource,omitempty" jsonschema:"Exact external_source to filter by, e.g. 'stashdb performer' or '<studioname> scrape' such as 'slr scrape'. Empty returns all sources."`
	Limit                   *int     `json:"limit,omitempty" jsonschema:"total number of external references to return (default 100, max 1000000)"`
	Offset                  *int     `json:"offset,omitempty" jsonschema:"starting offset for reading external references"`
}

type ListSceneExternalReferencesInput struct {
	Fields                  []string `json:"fields,omitempty" jsonschema:"Fields to return per external reference link. Defaults to a small set. id is always included."`
	SceneId                 uint     `json:"sceneId" jsonschema:"Internal database id of the scene, not the scene_id"`
	ExternalReferenceSource string   `json:"externalSource,omitempty" jsonschema:"Exact external_source to filter by, e.g. 'stashdb scene' or '<studioname> scrape'. Empty returns all sources."`
	Limit                   *int     `json:"limit,omitempty" jsonschema:"total number of external references to return (default 100, max 1000000)"`
	Offset                  *int     `json:"offset,omitempty" jsonschema:"starting offset for reading external references"`
}

type LookupStashDBExternalReferencesInput struct {
	References []string `json:"references" jsonschema:"StashDB references to look up, one per entry: a stashdb.org URL (…/scenes/, …/performers/ or …/studios/) or a bare StashDB id."`
	Fields     []string `json:"fields,omitempty" jsonschema:"Fields to return per external reference link. Defaults to a small set. id is always included."`
}

type LookupStashDBResult struct {
	Query          string           `json:"query"`
	ExternalSource string           `json:"external_source,omitempty"`
	ExternalId     string           `json:"external_id,omitempty"`
	Found          bool             `json:"found"`
	Error          string           `json:"error,omitempty"`
	Links          []map[string]any `json:"links,omitempty"`
}

type LookupStashDBOutput struct {
	Results []LookupStashDBResult `json:"results"`
}

type InternalTable string

const (
	InternalTableActors InternalTable = "actors"
	InternalTableScenes InternalTable = "scenes"
)

type UnlinkExternalReferenceInput struct {
	InternalTable  InternalTable `json:"internalTable" jsonschema:"XBVR table holding the row: 'actors' or 'scenes'"`
	InternalDbId   uint          `json:"internalDbId" jsonschema:"Row Id within internalTable"`
	Reference      string        `json:"reference" jsonschema:"External reference as a single argument: a stashdb.org URL or a bare external id."`
	ExternalSource string        `json:"externalSource,omitempty" jsonschema:"Required when reference is a bare id, e.g. 'stashdb scene' or 'stashdb performer'. Optional for URLs, but must match the URL type if given."`
}

type LinkSceneToStashDBInput struct {
	SceneId   string `json:"sceneId" jsonschema:"XBVR scene: numeric row id, or the scene_id such as 'slr-123'"`
	Reference string `json:"reference" jsonschema:"StashDB scene as a single argument: a stashdb.org/scenes/ URL or a bare StashDB scene id."`
}

type LinkActorToStashDBInput struct {
	ActorId   string `json:"actorId" jsonschema:"XBVR actor: numeric row id, or the actor name"`
	Reference string `json:"reference" jsonschema:"StashDB performer as a single argument: a stashdb.org/performers/ URL or a bare StashDB performer id."`
}

type RefreshStashDBPerformerInput struct {
	Reference string `json:"reference" jsonschema:"StashDB performer as a single argument: a stashdb.org/performers/ URL or a bare StashDB performer id."`
}

// ---- Handlers ----

func listActorExtRefHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListActorExternalReferencesInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListActorExternalReferencesInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := externalReferenceLinkProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, err
		}

		externalRefLinks, err := d.ListActorExternalReferences(ctx, in.ActorId, in.ExternalReferenceSource)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list actor external references: %w", err)
		}
		limit, offset := clampPaging(in.Limit, in.Offset, defaultLimit)
		return nil, externalReferenceListOutput(externalRefLinks, fields, limit, offset), nil
	}
}

func listSceneExtRefHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListSceneExternalReferencesInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListSceneExternalReferencesInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := externalReferenceLinkProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, err
		}

		externalRefLinks, err := d.ListSceneExternalReferences(ctx, in.SceneId, in.ExternalReferenceSource)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list scene external references: %w", err)
		}
		limit, offset := clampPaging(in.Limit, in.Offset, defaultLimit)
		return nil, externalReferenceListOutput(externalRefLinks, fields, limit, offset), nil
	}
}

func externalReferenceListOutput(links []models.ExternalReferenceLink, fields Selection, limit int, offset int) ListOutput {
	start := min(max(offset, 0), len(links))
	end := min(offset+max(limit, 0), len(links))
	page := links[start:end]

	return ListOutput{
		Total:   len(links),
		Offset:  offset,
		Limit:   limit,
		HasMore: end < len(links),
		Items:   externalReferenceLinkProj.ProjectAll(page, fields),
	}
}

// ---- Reverse lookup (external id -> XBVR rows) ----

func lookupStashDBExtRefHandler(d Deps) func(context.Context, *sdk.CallToolRequest, LookupStashDBExternalReferencesInput) (*sdk.CallToolResult, LookupStashDBOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in LookupStashDBExternalReferencesInput) (*sdk.CallToolResult, LookupStashDBOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := externalReferenceLinkProj.Resolve(in.Fields)
		if err != nil {
			return nil, LookupStashDBOutput{}, err
		}
		if len(in.References) == 0 {
			return nil, LookupStashDBOutput{}, fmt.Errorf("references must not be empty")
		}
		out := LookupStashDBOutput{Results: make([]LookupStashDBResult, 0, len(in.References))}
		for _, query := range in.References {
			candidates, err := parseStashDBReference(query, "")
			if err != nil {
				out.Results = append(out.Results, LookupStashDBResult{Query: query, Error: err.Error()})
				continue
			}
			result := LookupStashDBResult{Query: query}
			for _, c := range candidates {
				links, err := d.LookupStashDBExternalReferences(ctx, c.ExternalSource, c.ExternalId)
				if err != nil {
					return nil, LookupStashDBOutput{}, fmt.Errorf("lookup stashdb %s %s: %w", c.ExternalSource, c.ExternalId, err)
				}
				if len(links) > 0 {
					result.Found = true
					if result.ExternalSource == "" {
						result.ExternalSource = c.ExternalSource
						result.ExternalId = c.ExternalId
					}
					result.Links = append(result.Links, externalReferenceLinkProj.ProjectAll(links, fields)...)
				}
			}
			out.Results = append(out.Results, result)
		}
		return nil, out, nil
	}
}

// ---- Unlink ----

func unlinkExtRefHandler(d Deps) func(context.Context, *sdk.CallToolRequest, UnlinkExternalReferenceInput) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in UnlinkExternalReferenceInput) (*sdk.CallToolResult, GenericResponse, error) {
		candidates, err := parseStashDBReference(in.Reference, in.ExternalSource)
		if err != nil {
			return nil, GenericResponse{}, err
		}
		if len(candidates) != 1 {
			return nil, GenericResponse{}, fmt.Errorf("reference %q is ambiguous: pass externalSource ('stashdb scene', 'stashdb performer' or 'stashdb studio') with a bare id", in.Reference)
		}
		deleted, err := d.UnlinkExternalReference(ctx, string(in.InternalTable), in.InternalDbId, candidates[0].ExternalSource, candidates[0].ExternalId)
		if err != nil {
			return nil, GenericResponse{}, fmt.Errorf("unlink external reference: %w", err)
		}
		if deleted == 0 {
			return nil, GenericResponse{Done: true, Returncode: 200, ResponseMsg: fmt.Sprintf("no matching external_reference_link for %s %d / %s %s; nothing deleted", in.InternalTable, in.InternalDbId, candidates[0].ExternalSource, candidates[0].ExternalId)}, nil
		}
		return nil, GenericResponse{Done: true, Returncode: 200, ResponseMsg: fmt.Sprintf("deleted %d external_reference_link(s) for %s %d / %s %s", deleted, in.InternalTable, in.InternalDbId, candidates[0].ExternalSource, candidates[0].ExternalId)}, nil
	}
}

// ---- Link / refresh (StashDB fetch + link, with actor/scene updates) ----

// parseStashDBReferenceFor resolves one reference to exactly one candidate of
// the given source: a URL must be of that kind, while a bare id is taken as
// an id of that kind (the tool already says which kind it wants).
func parseStashDBReferenceFor(query string, source string) (stashDBReference, error) {
	candidates, err := parseStashDBReference(query, source)
	if err != nil {
		return stashDBReference{}, err
	}
	if len(candidates) != 1 {
		return stashDBReference{}, fmt.Errorf("reference %q did not resolve to a single %s", query, source)
	}
	return candidates[0], nil
}

func linkSceneToStashDBHandler(d Deps) func(context.Context, *sdk.CallToolRequest, LinkSceneToStashDBInput) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in LinkSceneToStashDBInput) (*sdk.CallToolResult, GenericResponse, error) {
		ref, err := parseStashDBReferenceFor(in.Reference, "stashdb scene")
		if err != nil {
			return nil, GenericResponse{}, err
		}
		if _, err := d.LinkSceneToStashDB(ctx, in.SceneId, ref.ExternalId); err != nil {
			return nil, GenericResponse{}, fmt.Errorf("link scene to stashdb: %w", err)
		}
		return nil, GenericResponse{Done: true, Returncode: 200, ResponseMsg: fmt.Sprintf("linked scene %s to stashdb scene %s", in.SceneId, ref.ExternalId)}, nil
	}
}

func linkActorToStashDBHandler(d Deps) func(context.Context, *sdk.CallToolRequest, LinkActorToStashDBInput) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in LinkActorToStashDBInput) (*sdk.CallToolResult, GenericResponse, error) {
		ref, err := parseStashDBReferenceFor(in.Reference, "stashdb performer")
		if err != nil {
			return nil, GenericResponse{}, err
		}
		if _, err := d.LinkActorToStashDB(ctx, in.ActorId, ref.ExternalId); err != nil {
			return nil, GenericResponse{}, fmt.Errorf("link actor to stashdb: %w", err)
		}
		return nil, GenericResponse{Done: true, Returncode: 200, ResponseMsg: fmt.Sprintf("linked actor %s to stashdb performer %s", in.ActorId, ref.ExternalId)}, nil
	}
}

func refreshStashDBPerformerHandler(d Deps) func(context.Context, *sdk.CallToolRequest, RefreshStashDBPerformerInput) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in RefreshStashDBPerformerInput) (*sdk.CallToolResult, GenericResponse, error) {
		ref, err := parseStashDBReferenceFor(in.Reference, "stashdb performer")
		if err != nil {
			return nil, GenericResponse{}, err
		}
		if err := d.RefreshStashDBPerformer(ctx, ref.ExternalId); err != nil {
			return nil, GenericResponse{}, fmt.Errorf("refresh stashdb performer: %w", err)
		}
		return nil, GenericResponse{Done: true, Returncode: 200, ResponseMsg: fmt.Sprintf("refreshed stashdb performer %s", ref.ExternalId)}, nil
	}
}

// ---- StashDB reference parsing ----

type stashDBReference struct {
	ExternalSource string
	ExternalId     string
}

// parseStashDBReference turns one StashDB reference into the (source, id)
// candidate(s) to look up. A URL (…/scenes/, …/performers/, …/studios/)
// yields exactly one candidate and the source is taken from the path; a bare
// id yields one candidate if externalSource is given, otherwise all three
// stashdb sources, since a bare id does not say which kind of record it is.
// Non-StashDB URLs are rejected.
func parseStashDBReference(query string, externalSource string) ([]stashDBReference, error) {
	q := strings.TrimRight(strings.TrimSpace(query), "/")
	if q == "" {
		return nil, fmt.Errorf("reference must not be empty")
	}
	lower := strings.ToLower(q)
	if strings.Contains(lower, "stashdb.org/") {
		for _, p := range []struct {
			marker string
			source string
		}{
			{"/scenes/", "stashdb scene"},
			{"/performers/", "stashdb performer"},
			{"/studios/", "stashdb studio"},
		} {
			if idx := strings.Index(lower, p.marker); idx >= 0 {
				id := q[idx+len(p.marker):]
				if cut := strings.IndexAny(id, "?#"); cut >= 0 {
					id = id[:cut]
				}
				id = strings.TrimRight(id, "/")
				if id == "" {
					return nil, fmt.Errorf("stashdb URL %q has no id after %s", query, p.marker)
				}
				if externalSource != "" && externalSource != p.source {
					return nil, fmt.Errorf("externalSource %q does not match URL type %q", externalSource, p.source)
				}
				return []stashDBReference{{ExternalSource: p.source, ExternalId: id}}, nil
			}
		}
		return nil, fmt.Errorf("unrecognised stashdb.org URL %q: expected /scenes/, /performers/ or /studios/", query)
	}
	if strings.Contains(q, "://") || strings.Contains(q, "/") {
		return nil, fmt.Errorf("reference %q is not a stashdb.org URL or a bare id", query)
	}
	if externalSource != "" {
		switch externalSource {
		case "stashdb scene", "stashdb performer", "stashdb studio":
			return []stashDBReference{{ExternalSource: externalSource, ExternalId: q}}, nil
		default:
			return nil, fmt.Errorf("externalSource %q is not a stashdb source ('stashdb scene', 'stashdb performer' or 'stashdb studio')", externalSource)
		}
	}
	return []stashDBReference{
		{ExternalSource: "stashdb scene", ExternalId: q},
		{ExternalSource: "stashdb performer", ExternalId: q},
		{ExternalSource: "stashdb studio", ExternalId: q},
	}, nil
}
