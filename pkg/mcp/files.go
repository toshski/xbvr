package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/api"
	"github.com/xbapps/xbvr/pkg/models"
)

// ---- Registration ----

func registerFileTools(s *sdk.Server, d Deps) {

	if d.ListFiles != nil {
		addTool(s, d, &sdk.Tool{
			Name: "list_files",
			Description: "List or search files in the XBVR library with optional filters and paging. " +
				"Use `fields` to limit output. Available fields: " + strings.Join(fileProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listFilesHandler(d))
	}

	if d.MatchFile != nil {
		addTool(s, d, &sdk.Tool{
			Name:        "match_file",
			Description: "Matches a file record to a scene using the scene_id, returns api http status",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false}, // important to flag tools that update
		}, matchFileHandler(d))
	}
}

// FileLister is the seam to the existing files query code.
type FileMatchState string

const (
	FileMatchStateAll       FileMatchState = ""
	FileMatchStateMatched   FileMatchState = "matched"
	FileMatchStateUnmatched FileMatchState = "unmatched"
)

type FileLister func(ctx context.Context, req api.RequestFileList) (total int, files []models.File, err error)
type ListFileInput struct {
	Limit           *int           `json:"limit,omitempty" jsonschema:"Total number of files to return (default 100, max 1000000)"`
	Offset          *int           `json:"offset,omitempty" jsonschema:"Starting offset for reading files"`
	Fields          []string       `json:"fields,omitempty" jsonschema:"Fields to return per file. Defaults to a small set. id is always included."`
	State           FileMatchState `json:"state,omitempty" jsonschema:"matched or unmatched with a scene, omit or leave blank for all files"`
	CreatedDate     []string       `json:"createdDate,omitempty" jsonschema:"Date range, exactly two values, from and to, in RFC3339 format. Searches based on the file creation time, not when it was added into XBVR"`
	Sort            string         `json:"sort,omitempty" jsonschema:"builtin sorts filename_asc, filename_desc, created_time_asc, created_time_desc, duration_asc, duration_desc, size_asc, size_desc, video_height_asc, video_height_desc, video_width_asc, video_width_desc, video_bitrate_asc, video_bitrate_desc, video_avgfps_val_asc, video_avgfps_val_desc or can specify any valid order by clause (exclude order by literal)"`
	Resolutions     []string       `json:"resolutions,omitempty" jsonschema:"below4k, 4k, 5k, 6k, above6k"`
	Framerates      []string       `json:"framerates,omitempty" jsonschema:"30fps, 60fps, other"`
	Bitrates        []string       `json:"bitrates,omitempty" jsonschema:"low, medium, high, ultra"`
	Filename        string         `json:"filename,omitempty"  jsonschema:"filename, can include extensions, do not include directory path, Support partial filename searching"`
	FilterSQL       string         `json:"filterSql,omitempty" jsonschema:"additional user supplied sql filter, exclude the Where literal. Column names should be qualified, eg files. Preload/Related table columns cannot be used in the FilterSQL"`
	DateCreatedFrom string         `json:"dateCreatedFrom,omitempty" jsonschema:"Files added into XBVR on or after this date, YYYY-MM-DD"`
	DateCreatedTo   string         `json:"dateCreatedTo,omitempty" jsonschema:"Files added into XBVR on or before this date, YYYY-MM-DD"`
	DateUpdatedFrom string         `json:"dateUpdatedFrom,omitempty" jsonschema:"Files modified on or after this date, YYYY-MM-DD"`
	DateUpdatedTo   string         `json:"dateUpdatedTo,omitempty" jsonschema:"Files modified on or before this date, YYYY-MM-DD"`
}

// ---- Handlers ----

func listFilesHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListFileInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListFileInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := fileProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false, ResponseMsg: err.Error()}, err
		}
		if err := validateFileDates(in); err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false, ResponseMsg: err.Error()}, err
		}

		limit, offset := clampPaging(in.Limit, in.Offset, defaultLimit)

		total, files, err := d.ListFiles(ctx, toFileRequest(in, limit, offset))
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list files: %w", err)
		}

		start := min(max(offset, 0), len(files))
		end := min(offset+max(limit, 0), len(files))
		page := files[start:end]

		out := ListOutput{
			Total:   total,
			Offset:  offset,
			Limit:   limit,
			HasMore: end < total,
			Items:   fileProj.ProjectAll(page, fields),
		}
		return nil, out, nil // SDK fills in text + structured content from out
	}
}

func toFileRequest(in ListFileInput, limit, offset int) api.RequestFileList {
	r := api.RequestFileList{
		//		Limit:            optional.NewInt(limit),
		//		Offset:           optional.NewInt(offset),
		State:       optStr(string(in.State)),
		CreatedDate: optStrs(in.CreatedDate),
		Sort:        optStr(in.Sort),
		MCPSortSQL:  optStr(in.Sort),
		Resolutions: optStrs(in.Resolutions),
		Framerates:  optStrs(in.Framerates),
		Bitrates:    optStrs(in.Bitrates),
		Filename:    optStr(in.Filename),

		FilterSQL:       optStr(in.FilterSQL),
		DateCreatedFrom: optStr(in.DateCreatedFrom),
		DatedCreatedTo:  optStr(in.DateCreatedTo),
		DateUpdatedFrom: optStr(in.DateUpdatedFrom),
		DateUpdatedTo:   optStr(in.DateUpdatedTo),
	}

	return r
}
func validateFileDates(in ListFileInput) error {
	return errors.Join(
		checkCreatedDate(in.CreatedDate),
		checkDateRange("dateCreatedFrom", in.DateCreatedFrom, "dateCreatedTo", in.DateCreatedTo),
		checkDateRange("dateUpdatedFrom", in.DateUpdatedFrom, "dateUpdatedTo", in.DateUpdatedTo),
	)
}

// checkCreatedDate requires createdDate to be omitted or an RFC3339 [from, to]
// pair, as api.ListFiles silently ignores or misreads anything else.
func checkCreatedDate(dates []string) error {
	if len(dates) == 0 {
		return nil
	}
	if len(dates) != 2 {
		return fmt.Errorf("createdDate must have exactly two values, from and to, got %d", len(dates))
	}
	from, err := time.Parse(time.RFC3339, dates[0])
	if err != nil {
		return fmt.Errorf("createdDate from must be in RFC3339 format, e.g. 2026-01-31T00:00:00Z, got %q", dates[0])
	}
	to, err := time.Parse(time.RFC3339, dates[1])
	if err != nil {
		return fmt.Errorf("createdDate to must be in RFC3339 format, e.g. 2026-01-31T00:00:00Z, got %q", dates[1])
	}
	if from.After(to) {
		return fmt.Errorf("createdDate from (%s) must not be after to (%s)", dates[0], dates[1])
	}
	return nil
}

type FileMatcher func(ctx context.Context, req api.RequestMatchFile) (total int, ret int, err error)
type MatchFileInput struct {
	FileId  uint   `json:"file_id" jsonschema:"Internal database Id of the file to be matched, while unlikely, the file can be matched to another scene already."`
	SceneId string `json:"scene_id" jsonschema:"The scene_id for the scene to match the file to, not to be confused with the scenes internal database id"`
}

func matchFileHandler(d Deps) func(context.Context, *sdk.CallToolRequest, MatchFileInput) (*sdk.CallToolResult, GenericResponse, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in MatchFileInput) (*sdk.CallToolResult, GenericResponse, error) {
		var apiparam api.RequestMatchFile
		apiparam.FileID = in.FileId
		apiparam.SceneID = in.SceneId

		return nil, GenericResponse{Returncode: api.MatchFile(apiparam), Done: true}, nil
	}
}
