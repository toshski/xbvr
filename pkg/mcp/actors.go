package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/markphelps/optional"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/api"
	"github.com/xbapps/xbvr/pkg/common"
	"github.com/xbapps/xbvr/pkg/models"
)

var log = &common.Log

// ---- Registration ----

func registerActorTools(s *sdk.Server, d Deps) {
	if d.ListActors != nil {
		addTool(s, d, &sdk.Tool{
			Name: "list_actors",
			Description: "List or search actors in the XBVR library with optional filters and paging. " +
				"Use `fields` to limit output. Available fields: " + strings.Join(actorProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listActorHandler(d))
	}
	if d.GetActorFilters != nil {
		addTool(s, d, &sdk.Tool{
			Name: "get_actor_filters",
			Description: "Gets the list of cast, site and attributes to search actors. " +
				"Values can be passed to the matching list_actors arguments.",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, getActorFiltersHandler(d))
	}
	if d.SetActorFlags != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "set_actor_flag",
			Description: "sets an actors watchlist or favourite flag ",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setActorFlagHandler(d))
	}
}

// ActorLister is the seam to the existing actor query code.
type ActorLister func(ctx context.Context, req models.RequestActorList) (total int, actors []models.Actor, err error)

type ListActorInput struct {
	// ensure tag names match the same field in models.RequestSceneList
	Fields []string `json:"fields,omitempty" jsonschema:"Fields to return per actor. Defaults to a small set."`

	DlState         string   `json:"dlState,omitempty" jsonschema:"specify available"`
	Limit           *int     `json:"limit,omitempty" jsonschema:"total number of actors to return"`
	Offset          *int     `json:"offset,omitempty" jsonschema:"starting offset for readin actors"`
	Lists           []string `json:"lists,omitempty" jsonschema:"valid values favourite, watchlist"`
	Cast            []string `json:"cast,omitempty" jsonschema:"list of actor names to include, prefix with a ! to exclude an actor"`
	Sites           []string `json:"sites,omitempty" jsonschema:"include actors at these sites, prefix with & for sites actors must be in and ! for sites they connot be in"`
	Attributes      []string `json:"attributes,omitempty" jsonschema:"get the list of valid attributes from get_actor_filters tool"`
	ActorFilter     string   `json:"actorFilter,omitempty" jsonschema:"filter actor name, alias, internal id of stashdb id or url, actor name or alias maybe partial names"`
	JumpTo          string   `json:"jumpTo,omitempty" jsonschema:"jump to actors starting with this letter"`
	MinAge          *int     `json:"min_age,omitempty" jsonschema:"minimum age"`
	MaxAge          *int     `json:"max_age,omitempty" jsonschema:"maximum age"`
	MinHeight       *int     `json:"min_height,omitempty" jsonschema:"minimum height"`
	MaxHeight       *int     `json:"max_height,omitempty" jsonschema:"minimum height"`
	MinWeight       *int     `json:"min_weight,omitempty" jsonschema:"minimum eight"`
	MaxWeight       *int     `json:"max_weight,omitempty" jsonschema:"minimum weight"`
	MinCount        *int     `json:"min_count,omitempty" jsonschema:"minimum scene count"`
	MaxCount        *int     `json:"max_count,omitempty" jsonschema:"minimum scene count"`
	MinAvail        *int     `json:"min_avail,omitempty" jsonschema:"minimum scenes available to play"`
	MaxAvail        *int     `json:"max_avail,omitempty" jsonschema:"maximum scenes available to play"`
	MinRating       *float64 `json:"min_rating,omitempty" jsonschema:"minimun actor rating"`
	MaxRating       *float64 `json:"max_rating,omitempty" jsonschema:"maximum actor rating"`
	MinSceneRating  *float64 `json:"min_scene_rating,omitempty" jsonschema:"minimum average scene rating for the actor"`
	MaxSceneRating  *float64 `json:"max_scene_rating,omitempty" jsonschema:"maximum average scene rating for the actor"`
	Sort            string   `json:"sort,omitempty" jsonschema:"builtin sorts name_asc, name_desc, rating_desc, rating_asc, scene_rating_desc, scene_added_desc, scene_release_desc, scene_added_desc, file_added_desc, birthday_desc, birthday_asc, added_desc, added_asc, modified_desc, modified_deasc, random, scene_count_desc, scene_available_desc or can specify any valid order by clause (exclude order by literal)"`
	FilterSQL       string   `json:"filterSql,omitempty" jsonschema:"additional user supplied sql filter, exclude the Where literal. Column names should be qualified, eg actors. Preload/Related table columns cannot be used in the FilterSQL"`
	Playlist        string   `json:"playlist,omitempty" jsonschema:"Use the user defined playlist/saved search params"`
	DateCreatedFrom string   `json:"dateCreatedFrom,omitempty" jsonschema:"Actors added on or after this date, YYYY-MM-DD"`
	DateCreatedTo   string   `json:"dateCreatedTo,omitempty" jsonschema:"Actors added on or before this date, YYYY-MM-DD"`
	DateUpdatedFrom string   `json:"dateUpdatedFrom,omitempty" jsonschema:"Actors modified on or after this date, YYYY-MM-DD"`
	DateUpdatedTo   string   `json:"dateUpdatedTo,omitempty" jsonschema:"Actors modified on or before this date, YYYY-MM-DD"`
}

// ---- Handler ----

func listActorHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListActorInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListActorInput) (*sdk.CallToolResult, ListOutput, error) {
		ca, _ := ctx.Value(ctxKey{}).(CalledAddr)

		// Validate fields first so a bad request never reaches the database.
		fields, err := actorProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false, ResponseMsg: err.Error()}, err
		}
		if err := validateActorDates(in); err != nil {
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

		request, err := toActorRequest(in, playlistParams, limit, offset)
		total, actors, err := d.ListActors(ctx, request)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list actor: %w", err)
		}
		for idx, actor := range actors {
			str := fmt.Sprintf(`{"dlState":"Any","lists":[],"cast":[],"sites":[],"tags":[],"attributes":[],"actorFilter":"%v","jumpTo":"","min_age":18,"max_age":100,"min_height":120,"max_height":220,"min_weight":25,"max_weight":150,"min_count":0,"max_count":150,"min_avail":0,"max_avail":150,"min_rating":0,"max_rating":5,"min_scene_rating":0,"max_scene_rating":5,"sort":"name_asc","cuepoint":[],"isAccessible":null,"isAvailable":null,"isWatched":null,"limit":null,"offset":null,"releaseMonth":null,"volume":0}`, actor.ID)
			addr := base64.StdEncoding.EncodeToString([]byte(str))
			actors[idx].XBVRUrl = fmt.Sprintf(`%s/ui/#/actors?q=%s`, getXbvrUrl(ca.Host), addr)
		}

		out := ListOutput{
			Total:   total,
			Offset:  offset,
			Limit:   limit,
			HasMore: offset+len(actors) < total,
			Items:   actorProj.ProjectAll(actors, fields),
		}
		return nil, out, nil // SDK fills in text + structured content from out
	}
}

func toActorRequest(in ListActorInput, playlist string, limit, offset int) (models.RequestActorList, error) {
	if strings.TrimSpace(playlist) != "" {
		var pl ListActorInput
		if err := json.Unmarshal([]byte(playlist), &pl); err != nil {
			return models.RequestActorList{}, fmt.Errorf("invalid playlist JSON: %w", err)
		}
		in = mergeActorPlaylist(in, pl)
	}

	r := models.RequestActorList{
		Limit:           optional.NewInt(limit),
		Offset:          optional.NewInt(offset),
		DlState:         optStr(in.DlState),
		Sort:            optStr(in.Sort),
		Lists:           optStrs(in.Lists),
		Cast:            optStrs(in.Cast),
		Sites:           optStrs(in.Sites),
		Attributes:      optStrs(in.Attributes),
		ActorFilter:     optStr(in.ActorFilter),
		JumpTo:          optStr(in.JumpTo),
		MinAge:          optInt(in.MinAge),
		MaxAge:          optInt(in.MaxAge),
		MinHeight:       optInt(in.MinHeight),
		MaxHeight:       optInt(in.MaxHeight),
		MinWeight:       optInt(in.MinWeight),
		MaxWeight:       optInt(in.MaxWeight),
		MinCount:        optInt(in.MinCount),
		MaxCount:        optInt(in.MaxCount),
		MinAvail:        optInt(in.MinAvail),
		MaxAvail:        optInt(in.MaxAvail),
		MinRating:       optFloat64(in.MinRating),
		MaxRating:       optFloat64(in.MaxRating),
		MinSceneRating:  optFloat64(in.MinSceneRating),
		MaxSceneRating:  optFloat64(in.MaxSceneRating),
		FilterSQL:       optStr(in.FilterSQL),
		DateCreatedFrom: optStr(in.DateCreatedFrom),
		DatedCreatedTo:  optStr(in.DateCreatedTo),
		DateUpdatedFrom: optStr(in.DateUpdatedFrom),
		DateUpdatedTo:   optStr(in.DateUpdatedTo),
	}

	r.Limit.Set(limit)
	r.Offset.Set(offset)
	return r, nil
}

// mergeScenePlaylist returns in with any unset fields filled from the playlist.
func mergeActorPlaylist(in, pl ListActorInput) ListActorInput {
	return ListActorInput{
		DlState:         pickStr(in.DlState, pl.DlState),
		Sort:            pickStr(in.Sort, pl.Sort),
		JumpTo:          pickStr(in.JumpTo, pl.JumpTo),
		ActorFilter:     pickStr(in.ActorFilter, pl.ActorFilter),
		FilterSQL:       pickStr(in.FilterSQL, pl.FilterSQL),
		DateCreatedFrom: pickStr(in.DateCreatedFrom, pl.DateCreatedFrom),
		DateCreatedTo:   pickStr(in.DateCreatedTo, pl.DateCreatedTo),
		DateUpdatedFrom: pickStr(in.DateUpdatedFrom, pl.DateUpdatedFrom),
		DateUpdatedTo:   pickStr(in.DateUpdatedTo, pl.DateUpdatedTo),

		MinAge:         pickPtr(in.MinAge, pl.MinAge),
		MaxAge:         pickPtr(in.MaxAge, pl.MaxAge),
		MinHeight:      pickPtr(in.MinHeight, pl.MinHeight),
		MaxHeight:      pickPtr(in.MaxHeight, pl.MaxHeight),
		MinWeight:      pickPtr(in.MinWeight, pl.MinWeight),
		MaxWeight:      pickPtr(in.MaxWeight, pl.MaxWeight),
		MinCount:       pickPtr(in.MinCount, pl.MinCount),
		MaxCount:       pickPtr(in.MaxCount, pl.MaxCount),
		MinAvail:       pickPtr(in.MinAvail, pl.MinAvail),
		MaxAvail:       pickPtr(in.MaxAvail, pl.MaxAvail),
		MinRating:      pickPtr(in.MinRating, pl.MinRating),
		MaxRating:      pickPtr(in.MaxRating, pl.MaxRating),
		MinSceneRating: pickPtr(in.MinSceneRating, pl.MinSceneRating),
		MaxSceneRating: pickPtr(in.MaxSceneRating, pl.MaxSceneRating),

		Lists:      pickSlice(in.Lists, pl.Lists),
		Sites:      pickSlice(in.Sites, pl.Sites),
		Cast:       pickSlice(in.Cast, pl.Cast),
		Attributes: pickSlice(in.Attributes, pl.Attributes),
	}
}

func validateActorDates(in ListActorInput) error {
	return errors.Join(
		checkDateRange("dateCreatedFrom", in.DateCreatedFrom, "dateCreatedTo", in.DateCreatedTo),
		checkDateRange("dateUpdatedFrom", in.DateUpdatedFrom, "dateUpdatedTo", in.DateUpdatedTo),
	)
}

// get actor filters
type ActorFilterData struct {
	Cast       []string `json:"cast" jsonschema:"list of cast members name to select "`
	Sites      []string `json:"sites" jsonschema:"a list of sites that actor select should have. prefix with a ! to list sites that they must not have a scene in or a & for sites they must be in. eg site1, site2, &site3, !site4 would include actors that must have a scene ion site3 and optionally on site1 and site2, but must not have a scene on sites4"`
	Attributes []string `json:"attributes" jsonschema:"a list of attributes that actor select should have. same logic as sites with the ! and & prefix"`
}

type ActorFiltersLister func(ctx context.Context) (ActorFilterData, error)
type ActorFilterOutput struct {
	Sites      []string `json:"sites"`
	Attributes []string `json:"attributes"`
}

func getActorFiltersHandler(d Deps) func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, ActorFilterOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, _ struct{}) (*sdk.CallToolResult, ActorFilterOutput, error) {
		f, err := d.GetActorFilters(ctx)
		if err != nil {
			return nil, ActorFilterOutput{}, fmt.Errorf("get actor filters: %w", err)
		}

		return nil, ActorFilterOutput{
			Sites:      nonNil(f.Sites),
			Attributes: nonNil(f.Attributes),
		}, nil
	}
}

// set actor flags
type ActorFlagInput struct {
	ActorID uint   `json:"actor_id" jsonschema:"the actors internal numeric database id"`
	Field   string `json:"field" jsonschema:"must be watchlist, favourite, trailerlist, needs_update, watched, is_hidden and wishlist"`
	Value   *bool  `json:"value,omitempty" jsonschema:"if omitted the field value will be toggled between true and false. do not use toggle if a specific value is required"`
}
type ActorFlagSetter func(ctx context.Context, req api.RequestToggleActorList) (ret int, err error)

func setActorFlagHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ActorFlagInput) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ActorFlagInput) (*sdk.CallToolResult, GenericResponse, error) {
		var r api.RequestToggleActorList
		r.ActorID = in.ActorID
		r.List = in.Field
		r.Value = in.Value
		ret, _ := d.SetActorFlags(ctx, r)

		return nil, GenericResponse{Done: true, Returncode: ret}, nil
	}
}
