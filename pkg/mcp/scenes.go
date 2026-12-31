package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/markphelps/optional"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/api"
	"github.com/xbapps/xbvr/pkg/models"
)

// ---- Registration ----

func registerSceneTools(s *sdk.Server, d Deps) {
	if d.ListScenes != nil {
		addTool(s, d, &sdk.Tool{
			Name: "list_scenes",
			Description: "List or search scenes in the XBVR library with optional filters and paging. " +
				"Use `fields` to limit output. Available fields: " + strings.Join(sceneProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listScenesHandler(d))
	}

	if d.GetSceneFilters != nil {
		addTool(s, d, &sdk.Tool{
			Name: "get_scene_filters",
			Description: "Gets the valid values to search scenes, for the groups requested: cast, tags, sites, release_month, volumes, attributes, cuepoints or all. " +
				"Only request the groups needed, cast and tags can be very large. " +
				"Values can be passed to the matching list_scenes arguments. Pass release_month as releaseMonth, cuepoints as cuepoint and the volume id as volume.",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, getSceneFiltersHandler(d))
	}
	if d.SetSceneFlags != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "set_scene_flag",
			Description: "Sets or toggles flags on a list of scenes, identified with the scene_id (e.g. 'slr-123'), not the internal database id. Flags supported are watchlist, favourite, trailerlist, needs_update, watched, is_hidden and wishlist",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setSceneFlagHandler(d))
	}
	if d.SetSceneRating != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "set_scene_ratings",
			Description: "sets the rating on a list of scenes, identified with the internal database id",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setSceneRatingHandler(d))
	}
	if d.SetSceneTag != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "set_scene_tags",
			Description: "adds or removes tags from scenes, identified with the internal database id",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setSceneTagHandler(d))
	}
	if d.BleveSearchScene != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "bleve_search_scenes",
			Description: "Fuzzy full-text search for scenes using a Bleve query. Use list_scenes first when looking for specific scenes, actors, sites, tags, dates or titles. Only use this tool if list_scenes finds no match, or for broad searches such as words in the description. Results are ranked by relevance and may include scenes that only vaguely match, so check them before treating any as a match. Bleve search fields are title, id (scene_id), description, released (date), site, cast, duration (minutes), added (scene record added date)",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, bleveSearchSceneHandler(d))
	}

}

type SceneDLState string

const (
	SceneDLStateHidden  SceneDLState = "hidden"
	SceneDLStateVisible SceneDLState = "visible"
)

type SceneLister func(ctx context.Context, req models.RequestSceneList) (total int, scenes []models.Scene, err error)
type ListScenesInput struct {
	// ensure tag names match the same field in models.RequestSceneList
	Limit            *int         `json:"limit,omitempty" jsonschema:"Max scenes to return  (default 100, max 1000000)"`
	Offset           *int         `json:"offset,omitempty" jsonschema:"Number of scenes to skip, for paging"`
	Fields           []string     `json:"fields,omitempty" jsonschema:"Fields to return per scene. Defaults to a small set. id is always included."`
	DlState          SceneDLState `json:"dlState,omitempty" jsonschema:"visible (default) excludes hidden scenes. hidden returns only hidden scenes"`
	IsAvailable      *bool        `json:"isAvailable,omitempty" jsonschema:"Only scenes with a matched file"`
	IsAccessible     *bool        `json:"isAccessible,omitempty" jsonschema:"Only scenes whose file is currently reachable"`
	IsWatched        *bool        `json:"isWatched,omitempty" jsonschema:"Filter by watched state"`
	TitleFilter      string       `json:"titleFilter,omitempty" jsonschema:"Filter by Title, Scene Id, Internal Db Id, Stashdb Id or Url, title maybe a partial title"`
	Lists            []string     `json:"lists,omitempty" jsonschema:"List names, e.g. favourite, watchlist"` // TODO: confirm values
	Sites            []string     `json:"sites,omitempty" jsonschema:"Site names, supports ! (must not have) prefixes"`
	Tags             []string     `json:"tags,omitempty" jsonschema:"Tag names, supports & (must have) and ! (must not have) prefixes"`
	Cast             []string     `json:"cast,omitempty" jsonschema:"Actor names, supports & (must have) and ! (must not have) prefixes"`
	Cuepoint         []string     `json:"cuepoint,omitempty" jsonschema:"Cuepoint filters, supports & (must have) and ! (must not have) prefixes"`
	Attributes       []string     `json:"attributes,omitempty" jsonschema:"Attribute filters, get valid values from the get_scene_filters tool. Supports & (must have) and ! (must not have) prefixes"`
	Volume           *int         `json:"volume,omitempty" jsonschema:"Volume ID"`
	ReleaseMonth     string       `json:"releaseMonth,omitempty" jsonschema:"Release month, YYYY-MM, get scenes from a specific month/year. For a date range use dateReleasedFrom and dateReleasedTo"`
	Playlist         string       `json:"playlist,omitempty" jsonschema:"Use the user defined playlist/saved search params."`
	Sort             string       `json:"sort,omitempty" jsonschema:"builtin sorts added_desc,added_asc,release_desc,release_asc,title_asc,title_desc,total_file_size_desc,total_file_size_asc,total_watch_time_desc,total_watch_time_asc,rating_desc,rating_asc,last_opened_desc,last_opened_asc,scene_added_desc,scene_updated_desc,script_published_desc,scene_id_desc,site_asc,random,alt_src_desc or can specify any valid order by clause (exclude order by literal)"`
	FilterSQL        string       `json:"filterSql,omitempty" jsonschema:"additional user supplied sql filter, exclude the Where literal. Column names should be qualified, eg scenes. Preload/Related table columns cannot be used in the FilterSQL"`
	DateReleasedFrom string       `json:"dateReleasedFrom,omitempty" jsonschema:"Scenes released on or after this date, YYYY-MM-DD"`
	DateReleasedTo   string       `json:"dateReleasedTo,omitempty" jsonschema:"Scenes released on or before this date, YYYY-MM-DD"`
	DateCreatedFrom  string       `json:"dateCreatedFrom,omitempty" jsonschema:"Scenes created in XBVR on or after this date, YYYY-MM-DD. Not the date a file was added to the scene"`
	DateCreatedTo    string       `json:"dateCreatedTo,omitempty" jsonschema:"Scenes created in XBVR on or before this date, YYYY-MM-DD. Not the date a file was added to the scene"`
	DateUpdatedFrom  string       `json:"dateUpdatedFrom,omitempty" jsonschema:"Scenes modified on or after this date, YYYY-MM-DD"`
	DateUpdatedTo    string       `json:"dateUpdatedTo,omitempty" jsonschema:"Scenes modified on or before this date, YYYY-MM-DD"`
}

func listScenesHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListScenesInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListScenesInput) (*sdk.CallToolResult, ListOutput, error) {
		ca, _ := ctx.Value(ctxKey{}).(CalledAddr)
		// Validate fields first so a bad request never reaches the database.
		fields, err := sceneProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false, ResponseMsg: err.Error()}, err
		}
		if err := validateSceneDates(in); err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false, ResponseMsg: err.Error()}, err
		}
		limit, offset := clampPaging(in.Limit, in.Offset, defaultLimit)

		playlistParams := "{}"
		if in.Playlist != "" {
			var playlist models.Playlist
			err = playlist.GetByNameType(in.Playlist, "scene")
			if err != nil || playlist.ID == 0 {
				return nil,
					ListOutput{Total: 0, Offset: 0, HasMore: false},
					errors.New(fmt.Sprintf("error getting playlist %s: %s", in.Playlist, err.Error()))
			}
			playlistParams = playlist.SearchParams
		}
		request, err := toSceneRequest(in, playlistParams, limit, offset)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false, ResponseMsg: err.Error()}, err
		}

		total, scenes, err := d.ListScenes(ctx, request)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list scenes: %w", err)
		}
		for idx, scene := range scenes {
			str := fmt.Sprintf(`{"dlState":"any","lists":[],"isAvailable":null,"isAccessible":null,"isHidden":false,"isWatched":null,"titleFilter":"%v","releaseMonth":"","cast":[],"sites":[],"tags":[],"cuepoint":[],"attributes":[],"volume":0,"sort":"release_desc"}`, scene.ID)
			addr := base64.StdEncoding.EncodeToString([]byte(str))
			scenes[idx].XBVRUrl = fmt.Sprintf(`%s/ui/#/?q=%s`, getXbvrUrl(ca.Host), addr)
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

func toSceneRequest(in ListScenesInput, playlist string, limit, offset int) (models.RequestSceneList, error) {
	if strings.TrimSpace(playlist) != "" {
		var pl ListScenesInput
		if err := json.Unmarshal([]byte(playlist), &pl); err != nil {
			return models.RequestSceneList{}, fmt.Errorf("invalid playlist JSON: %w", err)
		}
		in = mergeScenePlaylist(in, pl)
	}

	r := models.RequestSceneList{
		Limit:            optional.NewInt(limit),
		Offset:           optional.NewInt(offset),
		DlState:          optStr(string(in.DlState)),
		Released:         optStr(in.ReleaseMonth),
		Sort:             optStr(in.Sort),
		MCPSortSQL:       optStr(in.Sort),
		Lists:            optStrs(in.Lists),
		Sites:            optStrs(in.Sites),
		Tags:             optStrs(in.Tags),
		Cast:             optStrs(in.Cast),
		Cuepoint:         optStrs(in.Cuepoint),
		Attributes:       optStrs(in.Attributes),
		IsAvailable:      optBool(in.IsAvailable),
		IsAccessible:     optBool(in.IsAccessible),
		IsWatched:        optBool(in.IsWatched),
		TitleFilter:      optStr(in.TitleFilter),
		FilterSQL:        optStr(in.FilterSQL),
		DateReleasedFrom: optStr(in.DateReleasedFrom),
		DateReleasedTo:   optStr(in.DateReleasedTo),
		DateCreatedFrom:  optStr(in.DateCreatedFrom),
		DatedCreatedTo:   optStr(in.DateCreatedTo),
		DateUpdatedFrom:  optStr(in.DateUpdatedFrom),
		DateUpdatedTo:    optStr(in.DateUpdatedTo),
	}
	if in.Volume != nil {
		r.Volume = optional.NewInt(*in.Volume)
	}
	r.Limit.Set(limit)
	r.Offset.Set(offset)
	return r, nil
}

// mergeScenePlaylist returns in with any unset fields filled from the playlist.
func mergeScenePlaylist(in, pl ListScenesInput) ListScenesInput {
	return ListScenesInput{
		DlState:          pickStr(in.DlState, pl.DlState),
		ReleaseMonth:     pickStr(in.ReleaseMonth, pl.ReleaseMonth),
		Sort:             pickStr(in.Sort, pl.Sort),
		FilterSQL:        pickStr(in.FilterSQL, pl.FilterSQL),
		TitleFilter:      pickStr(in.TitleFilter, pl.TitleFilter),
		DateReleasedFrom: pickStr(in.DateReleasedFrom, pl.DateReleasedFrom),
		DateReleasedTo:   pickStr(in.DateReleasedTo, pl.DateReleasedTo),
		DateCreatedFrom:  pickStr(in.DateCreatedFrom, pl.DateCreatedFrom),
		DateCreatedTo:    pickStr(in.DateCreatedTo, pl.DateCreatedTo),
		DateUpdatedFrom:  pickStr(in.DateUpdatedFrom, pl.DateUpdatedFrom),
		DateUpdatedTo:    pickStr(in.DateUpdatedTo, pl.DateUpdatedTo),

		Lists:      pickSlice(in.Lists, pl.Lists),
		Sites:      pickSlice(in.Sites, pl.Sites),
		Tags:       pickSlice(in.Tags, pl.Tags),
		Cast:       pickSlice(in.Cast, pl.Cast),
		Cuepoint:   pickSlice(in.Cuepoint, pl.Cuepoint),
		Attributes: pickSlice(in.Attributes, pl.Attributes),

		IsAvailable:  pickPtr(in.IsAvailable, pl.IsAvailable),
		IsAccessible: pickPtr(in.IsAccessible, pl.IsAccessible),
		IsWatched:    pickPtr(in.IsWatched, pl.IsWatched),
		Volume:       pickPtr(in.Volume, pl.Volume),
	}
}

func validateSceneDates(in ListScenesInput) error {
	return errors.Join(
		checkDateRange("dateReleasedFrom", in.DateReleasedFrom, "dateReleasedTo", in.DateReleasedTo),
		checkDateRange("dateCreatedFrom", in.DateCreatedFrom, "dateCreatedTo", in.DateCreatedTo),
		checkDateRange("dateUpdatedFrom", in.DateUpdatedFrom, "dateUpdatedTo", in.DateUpdatedTo),
	)
}

// get scene filters
type FilterData struct {
	Cast          []string
	Tags          []string
	Sites         []string
	ReleaseMonths []string
	Volumes       []models.Volume
	Attributes    []string
	Cuepoints     []string
}

type SceneFiltersLister func(ctx context.Context) (FilterData, error)

// SceneFilterGroup values match the json names in SceneFilterOutput.
type SceneFilterGroup string

const (
	SceneFilterGroupAll          SceneFilterGroup = "all"
	SceneFilterGroupCast         SceneFilterGroup = "cast"
	SceneFilterGroupTags         SceneFilterGroup = "tags"
	SceneFilterGroupSites        SceneFilterGroup = "sites"
	SceneFilterGroupReleaseMonth SceneFilterGroup = "release_month"
	SceneFilterGroupVolumes      SceneFilterGroup = "volumes"
	SceneFilterGroupAttributes   SceneFilterGroup = "attributes"
	SceneFilterGroupCuepoints    SceneFilterGroup = "cuepoints"
)

type SceneFilterInput struct {
	Groups []SceneFilterGroup `json:"groups" jsonschema:"One or more filter groups to return, or all for every group"`
}

// omitzero, not omitempty: groups that were not requested are left nil and
// dropped, a requested group with no values is still returned as [].
type SceneFilterOutput struct {
	Cast          []string         `json:"cast,omitzero"`
	Tags          []string         `json:"tags,omitzero"`
	Sites         []string         `json:"sites,omitzero"`
	ReleaseMonths []string         `json:"release_month,omitzero"`
	Volumes       []map[string]any `json:"volumes,omitzero"`
	Attributes    []string         `json:"attributes,omitzero"`
	Cuepoints     []string         `json:"cuepoints,omitzero"`
}

func getSceneFiltersHandler(d Deps) func(context.Context, *sdk.CallToolRequest, SceneFilterInput) (*sdk.CallToolResult, SceneFilterOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in SceneFilterInput) (*sdk.CallToolResult, SceneFilterOutput, error) {
		if len(in.Groups) == 0 {
			return nil, SceneFilterOutput{}, errors.New("groups must contain at least one filter group, or all")
		}
		f, err := d.GetSceneFilters(ctx)
		if err != nil {
			return nil, SceneFilterOutput{}, fmt.Errorf("get filters: %w", err)
		}

		wanted := groupSelector(in.Groups)
		var out SceneFilterOutput
		if wanted(SceneFilterGroupCast) {
			out.Cast = nonNil(f.Cast)
		}
		if wanted(SceneFilterGroupTags) {
			out.Tags = nonNil(f.Tags)
		}
		if wanted(SceneFilterGroupSites) {
			out.Sites = nonNil(f.Sites)
		}
		if wanted(SceneFilterGroupReleaseMonth) {
			out.ReleaseMonths = nonNil(f.ReleaseMonths)
		}
		if wanted(SceneFilterGroupVolumes) {
			volFields, err := volumeProj.Resolve(nil) // defaults
			if err != nil {
				return nil, SceneFilterOutput{}, err
			}
			out.Volumes = volumeProj.ProjectAll(f.Volumes, volFields)
		}
		if wanted(SceneFilterGroupAttributes) {
			out.Attributes = nonNil(f.Attributes)
		}
		if wanted(SceneFilterGroupCuepoints) {
			out.Cuepoints = nonNil(f.Cuepoints)
		}
		return nil, out, nil
	}
}

// set actor flags
type SceneFlagField string

const (
	SceneFlagWatchlist   SceneFlagField = "watchlist"
	SceneFlagFavourite   SceneFlagField = "favourite"
	SceneFlagTrailerlist SceneFlagField = "trailerlist"
	SceneFlagNeedsUpdate SceneFlagField = "needs_update"
	SceneFlagWatched     SceneFlagField = "watched"
	SceneFlagIsHidden    SceneFlagField = "is_hidden"
	SceneFlagWishlist    SceneFlagField = "wishlist"
)

type SceneFlagInput struct {
	SceneID string         `json:"scene_id" jsonschema:"Scene scene_id, note not the internal database id"`
	Field   SceneFlagField `json:"field" jsonschema:"flag to set: watchlist, favourite, trailerlist, needs_update, watched, is_hidden or wishlist"`
	Value   *bool          `json:"value,omitempty" jsonschema:"if omitted the field value will be toggled between true and false. do not use toggle if a specific value is required"`
}

type SceneFlagInputList struct {
	SceneFlagInputs []SceneFlagInput `json:"flag_updates" jsonschema:"List of scenes and flag to update"`
}
type SceneFlagSetter func(ctx context.Context, req api.RequestToggleList) (ret int, err error)

func setSceneFlagHandler(d Deps) func(context.Context, *sdk.CallToolRequest, SceneFlagInputList) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in SceneFlagInputList) (*sdk.CallToolResult, GenericResponse, error) {
		var msg []string
		ret := 200
		for _, changeRequest := range in.SceneFlagInputs {
			var r api.RequestToggleList
			r.SceneID = changeRequest.SceneID
			r.List = string(changeRequest.Field)
			r.Value = changeRequest.Value
			httpcode, _ := d.SetSceneFlags(ctx, r)

			if httpcode != 200 {
				msg = append(msg, fmt.Sprintf("Updating scene %v: return code %v", r.SceneID, httpcode))
				ret = -1
			}
		}

		return nil, GenericResponse{Done: true, Returncode: ret, ResponseMsg: strings.Join(msg, ", ")}, nil
	}
}

// set scene ratings
type SceneRatingInput struct {
	ID     int     `json:"id" jsonschema:"Scene, internal database id"`
	Rating float64 `json:"star_rating" jsonschema:"0 to 5, in .5 increments"`
}
type SceneRatingInputList struct {
	SceneRatingUpdateRequests []SceneRatingInput `json:"rating_updates" jsonschema:"List of scene id and rating values"`
}
type SceneRatingSetter func(ctx context.Context, id int, req api.RequestSetSceneRating) (err error)

func setSceneRatingHandler(d Deps) func(context.Context, *sdk.CallToolRequest, SceneRatingInputList) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in SceneRatingInputList) (*sdk.CallToolResult, GenericResponse, error) {
		ret := http.StatusOK
		var msg []string
		for _, r := range in.SceneRatingUpdateRequests {
			doubled := r.Rating * 2
			if r.Rating < 0 || r.Rating > 5 || math.Trunc(doubled) != doubled {
				msg = append(msg, fmt.Sprintf("Error rating %v is invalid for scene %v", r.Rating, r.ID))
				ret = http.StatusBadRequest
				continue
			}

			var apiRequest api.RequestSetSceneRating
			apiRequest.Rating = r.Rating
			e := d.SetSceneRating(ctx, r.ID, apiRequest)
			if e != nil {
				msg = append(msg, fmt.Sprintf("Updating scene %v: %s", r.ID, e.Error()))
				ret = http.StatusBadRequest
			}
		}
		return nil, GenericResponse{Done: true, Returncode: ret, ResponseMsg: strings.Join(msg, ", ")}, nil
	}
}

// set scene tags

type TagAction string

const (
	TagActionAdd    TagAction = "add"
	TagActionRemove TagAction = "remove"
)

type SceneTagInput struct {
	ID     int       `json:"id" jsonschema:"Scene, internal database id"`
	Action TagAction `json:"action" jsonschema:"add or remove"`
	Tag    string    `json:"tag" jsonschema:"tag name"`
}
type SceneTagInputList struct {
	SceneTagUpdateRequests []SceneTagInput `json:"tag_updates" jsonschema:"List of scene ids and tag changes"`
}
type SceneTagSetter func(ctx context.Context, scene models.Scene, tags []string) (err error)

func setSceneTagHandler(d Deps) func(context.Context, *sdk.CallToolRequest, SceneTagInputList) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in SceneTagInputList) (*sdk.CallToolResult, GenericResponse, error) {
		ret := http.StatusOK
		var msg []string
		//ProcessTagChanges
		for _, r := range in.SceneTagUpdateRequests {

			var apiRequest api.RequestSetSceneRating
			apiRequest.Rating = 0
			var scene models.Scene
			err := scene.GetIfExistByPK(uint(r.ID))
			if err != nil {
				msg = append(msg, fmt.Sprintf("Error getting scene %v: %s", r.ID, err.Error()))
				ret = http.StatusBadRequest
				continue
			}
			names := TagNames(scene.Tags)
			var warn string
			if r.Action == "add" {
				names, warn = AddTag(names, r.Tag)

			}
			if r.Action == "remove" {
				names, warn = RemoveTag(names, r.Tag)

			}
			if warn != "" {
				msg = append(msg, fmt.Sprintf("Warning Scene Id %v: %s", r.ID, warn))
			}
			e := d.SetSceneTag(ctx, scene, names)
			if e != nil {
				msg = append(msg, fmt.Sprintf("Updating scene Id %v: %s", r.ID, e.Error()))
				ret = http.StatusBadRequest
			}
		}
		return nil, GenericResponse{Done: true, Returncode: ret, ResponseMsg: strings.Join(msg, ", ")}, nil
	}
}

type BleveSearchSceneInput struct {
	Limit  *int     `json:"limit,omitempty" jsonschema:"Max scenes to return  (default 25, max 1000000)"`
	Offset *int     `json:"offset,omitempty" jsonschema:"Number of scenes to skip, for paging"`
	Fields []string `json:"fields,omitempty" jsonschema:"Fields to return per scene. Defaults to a small set. id is always included."`
	Query  string   `json:"query" jsonschema:"query string to pass to bleve search"`
}

type SceneBleveSearcher func(ctx context.Context, r BleveSearchSceneInput) (scenes []models.Scene, err error, total uint64)

func bleveSearchSceneHandler(d Deps) func(context.Context, *sdk.CallToolRequest, BleveSearchSceneInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in BleveSearchSceneInput) (*sdk.CallToolResult, ListOutput, error) {
		ca, _ := ctx.Value(ctxKey{}).(CalledAddr)
		// Validate fields first so a bad request never reaches the database, also change the projection to include the search score.
		requested := in.Fields
		if len(requested) == 0 {
			requested = []string{"id", "title", "site", "_score"}
		}
		fields, err := sceneProj.Resolve(requested)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false, ResponseMsg: err.Error()}, err
		}

		limit, offset := clampPaging(in.Limit, in.Offset, 25)
		in.Limit = &limit
		in.Offset = &offset

		scenes, err, total := d.BleveSearchScene(ctx, in)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list scenes: %w", err)
		}

		for idx, scene := range scenes {
			str := fmt.Sprintf(`{"dlState":"any","lists":[],"isAvailable":null,"isAccessible":null,"isHidden":false,"isWatched":null,"titleFilter":"%v","releaseMonth":"","cast":[],"sites":[],"tags":[],"cuepoint":[],"attributes":[],"volume":0,"sort":"release_desc"}`, scene.ID)
			addr := base64.StdEncoding.EncodeToString([]byte(str))
			scenes[idx].XBVRUrl = fmt.Sprintf(`%s/ui/#/?q=%s`, getXbvrUrl(ca.Host), addr)
		}
		start := min(max(offset, 0), len(scenes))
		end := min(offset+max(limit, 0), len(scenes))
		page := scenes[start:end]

		out := ListOutput{
			Total:   int(total),
			Offset:  offset,
			HasMore: end < int(total),
			Limit:   *in.Limit,
			Items:   sceneProj.ProjectAll(page, fields),
		}
		return nil, out, nil // SDK fills in text + structured content from out
	}
}

// TagNames converts []models.Tag to a slice of tag names.
func TagNames(tags []models.Tag) []string {
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		names = append(names, t.Name)
	}
	return names
}

// AddTag appends name. If it is already present the slice is returned
// unchanged along with a warning.
func AddTag(names []string, name string) ([]string, string) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return names, "tag name is empty"
	}
	for _, n := range names {
		if n == name {
			return names, fmt.Sprintf("tag %q is already on this scene", name)
		}
	}
	return append(names, name), ""
}

// RemoveTag removes name. If it is not present the slice is returned
// unchanged along with a warning.
func RemoveTag(names []string, name string) ([]string, string) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return names, "tag name is empty"
	}
	out := make([]string, 0, len(names))
	found := false
	for _, n := range names {
		if n == name {
			found = true
			continue
		}
		out = append(out, n)
	}
	if !found {
		return names, fmt.Sprintf("tag %q is not on this scene", name)
	}
	return out, ""
}

// nonNil makes nil slices marshal as [] instead of null, which would fail
// output-schema validation (the schema says "array").
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
