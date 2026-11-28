package mcp

import "github.com/xbapps/xbvr/pkg/models"

// One Projector per exposed model. Built once at package init.
// Fields are discovered by reflection; deny/override/defaults tune what is exposed.

var sceneProj = NewProjector[models.Scene](
	WithDefaults[models.Scene]("id", "title", "site", "released", "is_watched"), // TODO: match real json names
	WithDeny[models.Scene](
	// TODO: heavy or internal fields, e.g. raw JSON blobs, file paths
	),
	// Example of reshaping a relation into something compact:
	// WithOverride("cast", func(s *models.Scene) any {
	// 	names := make([]string, 0, len(s.Cast))
	// 	for _, a := range s.Cast {
	// 		names = append(names, a.Name)
	// 	}
	// 	return names
	// }),
)
var actorProj = NewProjector[models.Actor](
	WithDefaults[models.Actor]("id", "name"), // TODO: match real json names
	WithDeny[models.Actor](
	// TODO: heavy or internal fields, e.g. raw JSON blobs, file paths
	),
	// Example of reshaping a relation into something compact:
	// WithOverride("cast", func(s *models.Scene) any {
	// 	names := make([]string, 0, len(s.Cast))
	// 	for _, a := range s.Cast {
	// 		names = append(names, a.Name)
	// 	}
	// 	return names
	// }),
)
var volumeProj = NewProjector[models.Volume](
	WithDefaults[models.Volume]("id", "name"),
	WithDeny[models.Volume](),
)

var fileProj = NewProjector[models.File](
	WithDefaults[models.File]("id", "filename"), // TODO: match real json names
	WithDeny[models.File](),                     // TODO: decide deliberately; paths reveal filesystem layout
)

// Later:
// var actorProj = NewProjector[models.Actor](WithDefaults[models.Actor]("id", "name"), ...)
