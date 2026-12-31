package mcp

import (
	"context"
	"fmt"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/models"
)

// ---- Registration ----

func registerSiteTools(s *sdk.Server, d Deps) {
	if d.ListSites != nil {
		addTool(s, d, &sdk.Tool{
			Name: "list_sites",
			Description: "List or search sites in the XBVR library. " +
				"Use `fields` to limit output. Available fields: " + strings.Join(siteProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listSitesHandler(d))
	}
}

// SiteLister is the seam to the existing files query code.
type SiteLister func(ctx context.Context) (total int, sites []models.Site, err error)
type ListSiteInput struct {
	Limit  *int     `json:"limit,omitempty" jsonschema:"Max sites to return (default 500, max 1000000)"`
	Offset *int     `json:"offset,omitempty" jsonschema:"Number of sites to skip, for paging"`
	Fields []string `json:"fields,omitempty" jsonschema:"Fields to return per site. Defaults to a small set. id is always included."`
	Id     string   `json:"id,omitempty" jsonschema:"internal site db id"`
	Name   string   `json:"name,omitempty" jsonschema:"site name"`
}

// ---- Handlers ----

func listSitesHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListSiteInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListSiteInput) (*sdk.CallToolResult, ListOutput, error) {
		// Validate fields first so a bad request never reaches the database.
		fields, err := siteProj.Resolve(in.Fields)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, err
		}

		limit, offset := clampPaging(in.Limit, in.Offset, 500)

		total, siteList, err := d.ListSites(ctx)
		if err != nil {
			return nil, ListOutput{Total: 0, Offset: 0, HasMore: false}, fmt.Errorf("list sites: %w", err)
		}
		// filter the list
		if in.Id != "" || in.Name != "" {
			var newList []models.Site
			total = 0
			for _, site := range siteList {
				if site.ID == in.Id || site.Name == in.Name {
					newList = append(newList, site)
					total = 1
					continue
				}
			}
			siteList = newList
		}

		start := min(max(offset, 0), len(siteList))
		end := min(offset+max(limit, 0), len(siteList))
		page := siteList[start:end]

		out := ListOutput{
			Total:   total,
			HasMore: end < total,
			Offset:  offset,
			Limit:   limit,
			Items:   siteProj.ProjectAll(page, fields),
		}
		return nil, out, nil // SDK fills in text + structured content from out
	}
}
