package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
			Description: "Gets the list of cast, tag, site, release_month, and attributes to search scenes. " +
				"Values can be passed to the matching list_scenes arguments (volumes give the volume id).",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, getSceneFiltersHandler(d))
	}
	if d.SetSceneFlags != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "set_scene_flag",
			Description: "sets a scenes flags, flags supported are watchlist, favourite, trailerlist, needs_update, watched, is_hidden and wishlist ",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setSceneFlagHandler(d))
	}
	if d.SetSceneRating != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "set_scene_ratings",
			Description: "sets a the rating of a list of scenes",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setSceneRatingHandler(d))
	}
	if d.SetSceneTag != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "set_scene_tags",
			Description: "adds or removes a tags from scenes",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setSceneTagHandler(d))
	}
	if d.BleveSearchScene != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "bleve_search_scenes",
			Description: "Can a search scene linked to a stashdb scene with the stashdb url or search scenes with a Bleve query. Bleve search fields are title, id (scene_id), description, released (date), site, cast, duration (minutes), added (scene record added date)",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, bleveSearchSceneHandler(d))
	}

}

type SceneLister func(ctx context.Context, req models.RequestSceneList) (total int, scenes []models.Scene, err error)
type ListScenesInput struct {
	// ensure tag names match the same field in models.RequestSceneList
	Limit            *int     `json:"limit,omitempty" jsonschema:"Max scenes to return (default 99999, max 99999)"`
	Offset           *int     `json:"offset,omitempty" jsonschema:"Number of scenes to skip, for paging"`
	Fields           []string `json:"fields,omitempty" jsonschema:"Fields to return per scene. Defaults to a small set. id is always included."`
	DlState          string   `json:"dlState,omitempty" jsonschema:"any(excluding hidden), available(IsAvailable and IsAccessible not hidden), downloaded(IsAvailable not hidden), missing(not IsAvailable and not hidden), hidden"`
	IsAvailable      *bool    `json:"isAvailable,omitempty" jsonschema:"Only scenes with a matched file"`
	IsAccessible     *bool    `json:"isAccessible,omitempty" jsonschema:"Only scenes whose file is currently reachable"`
	IsWatched        *bool    `json:"isWatched,omitempty" jsonschema:"Filter by watched state"`
	TitleFilter      string   `json:"titleFilter,omitempty" jsonschema:"Filter by Title, Scene Id, Internal Db Id, Stashdb Id or Url, title maybe a partial title"`
	Lists            []string `json:"lists,omitempty" jsonschema:"List names, e.g. favourite, watchlist"` // TODO: confirm values
	Sites            []string `json:"sites,omitempty" jsonschema:"Site names"`
	Tags             []string `json:"tags,omitempty" jsonschema:"Tag names"`
	Cast             []string `json:"cast,omitempty" jsonschema:"Actor names"`
	Cuepoint         []string `json:"cuepoint,omitempty" jsonschema:"Cuepoint filters"`
	Attributes       []string `json:"attributes,omitempty" jsonschema:"Attribute filters"`
	Volume           *int     `json:"volume,omitempty" jsonschema:"Volume ID"`
	ReleaseMonth     string   `json:"dateTo,omitempty" jsonschema:"Release month, YYYY-MM"`
	Playlist         string   `json:"playlist,omitempty" jsonschema:"Use the user defined playlist/saved search params."`
	Sort             string   `json:"sort,omitempty" jsonschema:"builtin sorts added_desc,added_asc,release_descrelease_asc,title_desc,total_file_size_desc,total_file_size_asc,total_watch_time_desc,total_watch_time_asc,rating_desc,rating_asc,last_opened_desc,last_opened_asc,scene_added_desc,scene_updated_asc,scene_updated_desc,last_ocount_desc,ocount_desc,script_published_desc,scene_id_desc,site_asc,random,alt_src_desc,studio_downloads_desc or can specify any valid order by clause (exclude order by literal)"`
	FilterSQL        string   `json:"filterSql,omitempty" jsonschema:"additional user supplied sql filter, exclude the Where literal. Column names should be qualified, eg scenes. Preload/Related table columns cannot be used in the FilterSQL"`
	DateReleasedFrom string   `json:"dateReleasedFrom,omitempty" jsonschema:"Scenes released on or after this date, YYYY-MM-DD"`
	DateReleasedTo   string   `json:"dateReleasedTo,omitempty" jsonschema:"Scenes released on or before this date, YYYY-MM-DD"`
	DateCreatedFrom  string   `json:"dateCreatedFrom,omitempty" jsonschema:"Scenes added on or after this date, YYYY-MM-DD"`
	DateCreatedTo    string   `json:"dateCreatedTo,omitempty" jsonschema:"Scenes added on or before this date, YYYY-MM-DD"`
	DateUpdatedFrom  string   `json:"dateUpdatedFrom,omitempty" jsonschema:"Scenes modified on or after this date, YYYY-MM-DD"`
	DateUpdatedTo    string   `json:"dateUpdatedTo,omitempty" jsonschema:"Scenes modified on or before this date, YYYY-MM-DD"`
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
		limit, offset := clampPaging(in.Limit, in.Offset)

		playlistParams := "{}"
		if in.Playlist != "" {
			var playlist models.Playlist
			err = playlist.GetByName(in.Playlist)
			if err != nil {
				return nil,
					ListOutput{Total: 0, Offset: 0, HasMore: false},
					errors.New(fmt.Sprintf("error getting playlist %s: %s", in.Playlist, err.Error()))
			}
			playlistParams = playlist.SearchParams
		}
		request, err := toSceneRequest(in, playlistParams, limit, offset)
		if err := validateSceneDates(in); err != nil {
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
type SceneFilterOutput struct {
	Cast          []string         `json:"cast"`
	Tags          []string         `json:"tags"`
	Sites         []string         `json:"sites"`
	ReleaseMonths []string         `json:"release_month"`
	Volumes       []map[string]any `json:"volumes"`
	Attributes    []string         `json:"attributes"`
	Cuepoints     []string         `json:"cuepoints"`
}

// No parameters: struct{} should reflect to an empty object schema (VERIFY in tools/list).
func getSceneFiltersHandler(d Deps) func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, SceneFilterOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, SceneFilterOutput, error) {
		f, err := d.GetSceneFilters(ctx)
		if err != nil {
			return nil, SceneFilterOutput{}, fmt.Errorf("get filters: %w", err)
		}

		volFields, err := volumeProj.Resolve(nil) // defaults
		if err != nil {
			return nil, SceneFilterOutput{}, err
		}

		return nil, SceneFilterOutput{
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

// set actor flags
type SceneFlagInput struct {
	SceneID string `json:"scene_id" jsonschema:"Scene scene_id, note not the internal database id"`
	Field   string `json:"field" jsonschema:"must be watchlist, favourite, trailerlist, needs_update, watched, is_hidden and wishlist"`
	Value   *bool  `json:"value,omitempty" jsonschema:"if omitted the field value will be toggled between true and false"`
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
			r.List = changeRequest.Field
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
		ret := 1
		var msg []string
		for _, r := range in.SceneRatingUpdateRequests {
			doubled := r.Rating * 2
			if r.Rating < 0 || r.Rating > 5 || math.Trunc(doubled) != doubled {
				msg = append(msg, fmt.Sprintf("Error rating %v is invalid for scene %v", r.Rating, r.ID))
				continue
			}

			var apiRequest api.RequestSetSceneRating
			apiRequest.Rating = r.Rating
			e := d.SetSceneRating(ctx, r.ID, apiRequest)
			if e != nil {
				msg = append(msg, fmt.Sprintf("Updating scene %v: %s", r.ID, e.Error()))
			}
		}
		return nil, GenericResponse{Done: true, Returncode: ret, ResponseMsg: strings.Join(msg, ", ")}, nil
	}
}

// set scene tags
type SceneTagInput struct {
	ID     int    `json:"id" jsonschema:"Scene, internal database id"`
	Action string `json:"action" jsonschema:"add or remove"`
	Tag    string `json:"tag" jsonschema:"tag name"`
}
type SceneTagInputList struct {
	SceneTagUpdateRequests []SceneTagInput `json:"tag_updates" jsonschema:"List of scene ids and tag changes"`
}
type SceneTagSetter func(ctx context.Context, scene models.Scene, tags []string) (err error)

func setSceneTagHandler(d Deps) func(context.Context, *sdk.CallToolRequest, SceneTagInputList) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in SceneTagInputList) (*sdk.CallToolResult, GenericResponse, error) {
		ret := 1
		var msg []string
		//ProcessTagChanges
		for _, r := range in.SceneTagUpdateRequests {

			var apiRequest api.RequestSetSceneRating
			apiRequest.Rating = 0
			var scene models.Scene
			err := scene.GetIfExistByPK(uint(r.ID))
			if err != nil {
				msg = append(msg, fmt.Sprintf("Error getting scene %v: %s", r.ID, err.Error()))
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
			}
		}
		return nil, GenericResponse{Done: true, Returncode: ret, ResponseMsg: strings.Join(msg, ", ")}, nil
	}
}

type BleveSearchSceneInput struct {
	Limit  *int     `json:"limit,omitempty" jsonschema:"Max scenes to return (default 99999, max 99999)"`
	Offset *int     `json:"offset,omitempty" jsonschema:"Number of scenes to skip, for paging"`
	Fields []string `json:"fields,omitempty" jsonschema:"Fields to return per scene. Defaults to a small set. id is always included."`
	Query  string   `json:"query" jsonschema:"query string to pass to bleve search package or search stashdb with its scene url"`
}

type SceneBleveSearcher func(ctx context.Context, r BleveSearchSceneInput) (scenes []models.Scene, err error, total uint64)

func bleveSearchSceneHandler(d Deps) func(context.Context, *sdk.CallToolRequest, BleveSearchSceneInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in BleveSearchSceneInput) (*sdk.CallToolResult, ListOutput, error) {
		ca, _ := ctx.Value(ctxKey{}).(CalledAddr)
		// Validate fields first so a bad request never reaches the database, also change the projection to include the search score.
		searchProj := sceneProj
		test := []string{"id", "title", "site", "_score"}
		searchProj.SetDefaults(test)
		fields, err := sceneProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false, ResponseMsg: err.Error()}, err
		}
		limit, offset := clampPaging(in.Limit, in.Offset)
		in.Limit = &limit
		in.Offset = &offset

		scenes, err, total := d.BleveSearchScene(ctx, in)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list scenes: %w", err)
		}
		switch {
		case offset < 0:
			offset = 0
		case offset > len(scenes):
			offset = len(scenes) // yields an empty slice rather than a panic
		}
		scenes = scenes[offset:]

		for idx, scene := range scenes {
			str := fmt.Sprintf(`{"dlState":"any","lists":[],"isAvailable":null,"isAccessible":null,"isHidden":false,"isWatched":null,"titleFilter":"%v","releaseMonth":"","cast":[],"sites":[],"tags":[],"cuepoint":[],"attributes":[],"volume":0,"sort":"release_desc"}`, scene.ID)
			addr := base64.StdEncoding.EncodeToString([]byte(str))
			scenes[idx].XBVRUrl = fmt.Sprintf(`%s/ui/#/?q=%s`, getXbvrUrl(ca.Host), addr)
		}

		out := ListOutput{
			Total:   int(total),
			Offset:  offset,
			Limit:   limit,
			HasMore: uint64(offset+len(scenes)) < total,
			Items:   sceneProj.ProjectAll(scenes, fields),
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
