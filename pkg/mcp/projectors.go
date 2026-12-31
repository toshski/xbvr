package mcp

import "github.com/xbapps/xbvr/pkg/models"

// One Projector per exposed model or reference model. Built once at package init.
// Fields are discovered by reflection; deny/override/defaults tune what is exposed.

var actorProj = NewProjector[models.Actor](
	WithDefaults[models.Actor]("id", "name"),
	WithRelation[models.Actor, models.Scene]("scenes", sceneRelatedProj, func(a *models.Actor) []models.Scene { return a.Scenes }),
	// not loaded by the actor query, addActorLinks fills these in
	WithOverride("aka_groups", func(*models.Actor) any { return []AkaGroupRef{} }),
	WithOverride("aka_members", func(*models.Actor) any { return []AkaMember{} }),
	WithOverride("stashdb_links", func(*models.Actor) any { return []StashDBLink{} }),
)
var tagProj = NewProjector[TagRecord](
	WithDefaults[TagRecord]("id", "name", "count", "tag_groups"),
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

var externalReferenceLinkProj = NewProjector[models.ExternalReferenceLink](
	WithDefaults[models.ExternalReferenceLink]("id", "internal_table", "internal_db_id", "internal_name_id", "external_source", "external_id"),
	WithSingleRelation[models.ExternalReferenceLink, models.ExternalReference]("external_reference", externalReferenceRelatedProj, func(el *models.ExternalReferenceLink) models.ExternalReference { return el.ExternalReference }),
)

var castRelatedProj = NewProjector[models.Actor](
	WithDefaults[models.Actor]("id", "name"),
	WithDeny[models.Actor]("scenes", "aka_groups", "image_url", "image_arr", "biography", "urls", "tattoos", "piercings"), // deny what you never want via this path
)
var tagRelatedProj = NewProjector[models.Tag](WithDefaults[models.Tag]("id", "name"), WithDeny[models.Tag]("scenes"))

var sceneProj = NewProjector[models.Scene](
	WithDefaults[models.Scene]("id", "title", "site", "release_date", "is_watched"),
	WithDeny[models.Scene]("history"),
	WithRelation[models.Scene, models.Actor]("cast", castRelatedProj, func(s *models.Scene) []models.Actor { return s.Cast }),
	WithRelation[models.Scene, models.Tag]("tags", tagRelatedProj, func(s *models.Scene) []models.Tag { return s.Tags }),
	WithRelation[models.Scene, models.File]("file", fileProj, func(s *models.Scene) []models.File { return s.Files }),
	WithRelation[models.Scene, models.SceneCuepoint]("cuepoints", cuepointRelatedProj, func(s *models.Scene) []models.SceneCuepoint { return s.Cuepoints }),
)

var cuepointRelatedProj = NewProjector[models.SceneCuepoint](
	WithDefaults[models.SceneCuepoint]("id", "name", "time_start"),
)

var externalReferenceRelatedProj = NewProjector[models.ExternalReference](
	WithDefaults[models.ExternalReference]("id", "external_source", "external_id", "external_url"),
	WithDeny[models.ExternalReference]("xbvr_links", "udf_bool1", "udf_bool2"),
)

var sceneRelatedProj = NewProjector[models.Scene](
	WithDefaults[models.Scene]("id", "scene_id", "title", "site"),
	WithDeny[models.Scene]("cast", "tags", "file", "cuepoints", "history", "alternate_source"),
)
