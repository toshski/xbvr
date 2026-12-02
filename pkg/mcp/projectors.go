package mcp

import "github.com/xbapps/xbvr/pkg/models"

// One Projector per exposed model or reference model. Built once at package init.
// Fields are discovered by reflection; deny/override/defaults tune what is exposed.

var actorProj = NewProjector[models.Actor](
	WithDefaults[models.Actor]("id", "name"),
	WithRelation[models.Actor, models.Scene]("scenes", sceneRefProj, func(a *models.Actor) []models.Scene { return a.Scenes }),
)
var volumeProj = NewProjector[models.Volume](
	WithDefaults[models.Volume]("id", "path"),
	WithDeny[models.Volume](),
)

var fileProj = NewProjector[models.File](
	WithDefaults[models.File]("id", "filename"),
)

var siteProj = NewProjector[models.Site](
	WithDefaults[models.Site]("id", "name"),
	WithDeny[models.Site]("is_builtin", "matching_params"),
)

var playlistProj = NewProjector[models.Playlist](
	WithDefaults[models.Playlist]("id", "name", "playlist_type"),
	WithDeny[models.Playlist]("ordering", "is_smart"),
)

var castRefProj = NewProjector[models.Actor](
	WithDefaults[models.Actor]("id", "name"),
	WithDeny[models.Actor]("scenes", "aka_groups", "image_url", "image_arr", "biography", "urls", "tattoos", "piercings"), // deny what you never want via this path
)
var tagRefProj = NewProjector[models.Tag](WithDefaults[models.Tag]("id", "name"), WithDeny[models.Tag]("scenes"))

var sceneProj = NewProjector[models.Scene](
	WithDefaults[models.Scene]("id", "title", "site", "release_date", "is_watched"),
	WithDeny[models.Scene]("history", "alternate_source"),
	WithRelation[models.Scene, models.Actor]("cast", castRefProj, func(s *models.Scene) []models.Actor { return s.Cast }),
	WithRelation[models.Scene, models.Tag]("tags", tagRefProj, func(s *models.Scene) []models.Tag { return s.Tags }),
	WithRelation[models.Scene, models.File]("file", fileProj, func(s *models.Scene) []models.File { return s.Files }),
	WithRelation[models.Scene, models.SceneCuepoint]("cuepoints", cuepointRefProj, func(s *models.Scene) []models.SceneCuepoint { return s.Cuepoints }),
)

var cuepointRefProj = NewProjector[models.SceneCuepoint](
	WithDefaults[models.SceneCuepoint]("id", "name", "time_start"),
)

var sceneRefProj = NewProjector[models.Scene](
	WithDefaults[models.Scene]("id", "scene_id", "title", "site"),
	WithDeny[models.Scene]("cast", "tags", "file", "cuepoints", "history", "alternate_source"),
)
