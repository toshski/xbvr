package server

import (
	"context"
	"fmt"
	"strings"

	"github.com/xbapps/xbvr/pkg/api"
	"github.com/xbapps/xbvr/pkg/config"
	"github.com/xbapps/xbvr/pkg/mcp"
	"github.com/xbapps/xbvr/pkg/models"
	"github.com/xbapps/xbvr/pkg/tasks"
)

func setMcpDeps() mcp.Deps {
	deps := mcp.Deps{
		ListScenes: func(ctx context.Context, r models.RequestSceneList) (int, []models.Scene, error) {
			res, err := models.QueryScenesWithErrorResp(r, true)
			return res.Results, res.Scenes, err
		},
		GetSceneFilters: func(ctx context.Context) (mcp.FilterData, error) {
			fs := api.GetFilters("", "")
			return mcp.FilterData(fs), nil
		},
		SetSceneFlags: func(ctx context.Context, r api.RequestToggleList) (int, error) {
			ret := api.ToggleSceneFlags(r)
			return ret, nil
		},
		SetSceneRating: func(ctx context.Context, id int, r api.RequestSetSceneRating) error {
			_, err := api.RateScene(id, r)
			return err
		},
		SetSceneTag: func(ctx context.Context, scene models.Scene, tags []string) error {
			api.ProcessTagChanges(&scene, &tags, nil)
			return nil
		},
		BleveSearchScene: func(ctx context.Context, r mcp.BleveSearchSceneInput) ([]models.Scene, error, uint64) {
			res, err, total := api.SearchSceneIndex(r.Query, *r.Limit+*r.Offset)
			return res, err, total
		},
		ListActors: func(ctx context.Context, r models.RequestActorList) (int, []models.Actor, error) {
			res, err := models.QueryActors(r, true)
			return res.Results, res.Actors, err
		},
		GetActorFilters: func(ctx context.Context) (mcp.ActorFilterData, error) {
			fa := api.GetActorFilters()
			return mcp.ActorFilterData(fa), nil
		},
		SetActorFlags: func(ctx context.Context, r api.RequestToggleActorList) (int, error) {
			ret := api.ToggleActorList(r)
			return ret, nil
		},
		ListFiles: func(ctx context.Context, r api.RequestFileList) (int, []models.File, error) {
			res, err := api.ListFiles(r)
			return len(res), res, err
		},
		MatchFile: func(ctx context.Context, r api.RequestMatchFile) (int, int, error) {
			return 0, api.MatchFile(r), nil
		},
		ListSites: func(ctx context.Context) (int, []models.Site, error) {
			res, err := api.ListSitesWithDB(nil)
			return len(res), res, err
		},
		ListVolumes: func(ctx context.Context) (int, []models.Volume, error) {
			res, err := api.ListStorage()
			return len(res.Volumes), res.Volumes, err
		},
		ScanVolumes: func(ctx context.Context, id int) error {
			go tasks.RescanVolumes(id)
			return nil
		},
		ScrapSites: func(ctx context.Context, siteId string) error {
			if siteId == "" {
				siteId = "_enabled"
			}
			go tasks.Scrape(siteId, "", "")
			return nil
		},
		ListPlaylists: func(ctx context.Context, playlisttype string) ([]models.Playlist, error) {
			res := api.ListPlaylists(playlisttype)
			return res, nil
		},
		ListActorExternalRef: func(ctx context.Context, actorId uint) ([]models.ExternalReferenceLink, error) {
			res := api.ReadExtRefs(actorId)
			return res, nil
		},
		Allow: func(tool string, readOnly bool) error {
			a := config.Config.Advanced
			if !readOnly && a.McpReadOnly {
				return fmt.Errorf("Server is in read-only mode; %s is disabled. Disable readonly in XBVR Options/Advanced/MCP Server", tool)
			}
			if strings.Contains(a.McpDisabledTools, tool) {
				return fmt.Errorf("tool %s has been disabled in settings. check in XBVR Options/Advanced/MCP Server", tool)
			}
			return nil
		},
	}
	return deps
}
