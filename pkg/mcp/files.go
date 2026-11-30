package mcp

import (
	"context"
	"fmt"
	"strings"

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
			Description: "Matches a file record to a scene, returns api http status",
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false}, // important to flag tools that update
		}, matchFileHandler(d))
	}

}

// FileLister is the seam to the existing files query code.
type FileLister func(ctx context.Context, req api.RequestFileList) (total int, files []models.File, err error)
type ListFileInput struct {
	Fields          []string `json:"fields,omitempty" jsonschema:"Fields to return per file. Defaults to a small set. id is always included."`
	State           string   `json:"state,omitempty" jsonschema:"matched or unmatched with a scene"`
	CreatedDate     []string `json:"createdDate,omitempty" jsonschema:"use RFC3339 format"`
	Sort            string   `json:"sort,omitempty" jsonschema:"builtin sorts filename_asc, filename_desc, created_time_asc, created_time_desc, is_watched, duration_asc, duration_desc, size_asc, size_desc, video_height_asc, video_height_desc, video_width_asc, video_width_desc, video_bitrate_asc, video_bitrate_desc, video_avgfps_val_asc, video_avgfps_val_desc or can specify any valid order by clause (exclude order by literal)"`
	Resolutions     []string `json:"resolutions,omitempty" jsonschema:"below4k, 4k, 5k, 6k, above6k"`
	Framerates      []string `json:"framerates,omitempty" jsonschema:"30fps, 60fps, other"`
	Bitrates        []string `json:"bitrates,omitempty" jsonschema:"low, medium, high, ultraultra"`
	Filename        string   `json:"filename,omitempty" `
	FilterSQL       string   `json:"filterSql,omitempty" jsonschema:"additional user supplied sql filter, exclude the where literal"`
	DateCreatedFrom string   `json:"dateCreatedFrom,omitempty" jsonschema:"Date File db row Created From"`
	DatedCreatedTo  string   `json:"datedCreatedTo,omitempty" jsonschema:"Date File db row Created Until"`
	DateUpdatedFrom string   `json:"dateUpdatedFrom,omitempty" jsonschema:"Date File db row Modified From"`
	DateUpdatedTo   string   `json:"dateUpdatedTo,omitempty" jsonschema:"Date File db row Modified Until"`
}

// ---- Handlers ----

func listFilesHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListFileInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListFileInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := fileProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{}, err
		}

		//limit, offset := clampPaging(in.Limit, in.Offset)
		limit := defaultLimit
		offset := 0

		total, files, err := d.ListFiles(ctx, toFileRequest(in, limit, offset))
		if err != nil {
			return nil, ListOutput{}, fmt.Errorf("list files: %w", err)
		}

		out := ListOutput{
			Total:   total,
			Offset:  offset,
			Limit:   limit,
			HasMore: offset+len(files) < total,
			Items:   fileProj.ProjectAll(files, fields),
		}
		return nil, out, nil // SDK fills in text + structured content from out
	}
}

func toFileRequest(in ListFileInput, limit, offset int) api.RequestFileList {
	r := api.RequestFileList{
		//		Limit:            optional.NewInt(limit),
		//		Offset:           optional.NewInt(offset),
		State:       optStr(in.State),
		Sort:        optStr(in.Sort),
		Resolutions: optStrs(in.Resolutions),
		Framerates:  optStrs(in.Framerates),
		Bitrates:    optStrs(in.Bitrates),
		Filename:    optStr(in.Filename),

		FilterSQL:        optStr(in.FilterSQL),
		DateCreatedFrom:  optStr(in.DateCreatedFrom),
		DatedCreatedTo:   optStr(in.DatedCreatedTo),
		DateModifiedFrom: optStr(in.DateUpdatedFrom),
		DateUpdatedTo:    optStr(in.DateUpdatedTo),
	}

	return r
}

type FileMatcher func(ctx context.Context, req api.RequestMatchFile) (total int, ret int, err error)
type MatchFileInput struct {
	FileId  uint   `json:"file_id" jsonschema:"Internal database Id for the file to be match, while unlikely, the file can be match to another scene already."`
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
