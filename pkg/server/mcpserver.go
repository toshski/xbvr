package server

import (
	"context"
	"encoding/json"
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
			j, _ := json.Marshal(r)
			log.Infof("MCP list_scenes: %s", j)
			res, err := models.QueryScenesWithErrorResp(r, true)
			return res.Results, res.Scenes, err
		},
		GetSceneFilters: func(ctx context.Context) (mcp.FilterData, error) {
			log.Infof("MCP get_scene_filters:")
			fs := api.GetFilters("", "")
			return mcp.FilterData(fs), nil
		},
		SetSceneFlags: func(ctx context.Context, r api.RequestToggleList) (int, error) {
			j, _ := json.Marshal(r)
			log.Infof("MCP set_scene_flag: %s", j)
			ret := api.ToggleSceneFlags(r)
			return ret, nil
		},
		SetSceneRating: func(ctx context.Context, id int, r api.RequestSetSceneRating) error {
			j, _ := json.Marshal(r)
			log.Infof("MCP set_scene_rating: %s", j)
			_, err := api.RateScene(id, r)
			return err
		},
		SetSceneTag: func(ctx context.Context, scene models.Scene, tags []string) error {
			log.Infof("MCP set_scene_tag: %s %s", scene.SceneID, tags)
			api.ProcessTagChanges(&scene, &tags, nil)
			return nil
		},
		BleveSearchScene: func(ctx context.Context, r mcp.BleveSearchSceneInput) ([]models.Scene, error, uint64) {
			j, _ := json.Marshal(r)
			log.Infof("MCP list_scenes: %s", j)
			res, err, total := api.SearchSceneIndex(r.Query, *r.Limit+*r.Offset)
			return res, err, total
		},
		ListActors: func(ctx context.Context, r models.RequestActorList) (int, []models.Actor, error) {
			j, _ := json.Marshal(r)
			log.Infof("MCP list_actors: %s", j)
			res, err := models.QueryActors(r, true)
			return res.Results, res.Actors, err
		},
		GetActorFilters: func(ctx context.Context) (mcp.ActorFilterData, error) {
			log.Infof("MCP get_actor_filters:")
			fa := api.GetActorFilters()
			return mcp.ActorFilterData(fa), nil
		},
		SetActorFlags: func(ctx context.Context, r api.RequestToggleActorList) (int, error) {
			j, _ := json.Marshal(r)
			log.Infof("MCP set_actor_flag: %s", j)

			ret := api.ToggleActorList(r)
			return ret, nil
		},
		ListFiles: func(ctx context.Context, r api.RequestFileList) (int, []models.File, error) {
			j, _ := json.Marshal(r)
			log.Infof("MCP list_files: %s", j)
			res, err := api.ListFiles(r)
			return len(res), res, err
		},
		MatchFile: func(ctx context.Context, r api.RequestMatchFile) (int, int, error) {
			j, _ := json.Marshal(r)
			log.Infof("MCP match_file: %s", j)
			return 0, api.MatchFile(r), nil
		},
		ListSites: func(ctx context.Context) (int, []models.Site, error) {
			log.Infof("MCP list_sites: ")
			res, err := api.ListSitesWithDB(nil)
			return len(res), res, err
		},
		ListVolumes: func(ctx context.Context) (int, []models.Volume, error) {
			log.Infof("MCP list_volumes: ")
			res, err := api.ListStorage()
			return len(res.Volumes), res.Volumes, err
		},
		ScanVolumes: func(ctx context.Context, id int) error {
			log.Infof("MCP scan_volumes: %v", id)
			go tasks.RescanVolumes(id)
			return nil
		},
		ScrapSites: func(ctx context.Context, siteId string) error {
			log.Infof("MCP scrape_site: %s", siteId)
			if siteId == "" {
				siteId = "_enabled"
			}
			go tasks.Scrape(siteId, "", "")
			return nil
		},
		ListPlaylists: func(ctx context.Context, playlisttype string) ([]models.Playlist, error) {
			log.Infof("MCP list_Playlist: ")
			res := api.ListPlaylists(playlisttype)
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
