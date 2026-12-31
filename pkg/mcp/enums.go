package mcp

import (
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"
)

// enumOf builds a string schema that only accepts the given values.
func enumOf[T ~string](values ...T) *jsonschema.Schema {
	s := &jsonschema.Schema{Type: "string"}
	for _, v := range values {
		s.Enum = append(s.Enum, string(v))
	}
	return s
}

// enumSchemas maps each enum type to the values clients may send. Go cannot
// list a type's constants at runtime, so a new constant must be added here too,
// otherwise the server rejects it as invalid input.
//
// ActorDLState is deliberately left out: list_actors ignores dlState, so there
// is no reason to reject a value for it.
var enumSchemas = &jsonschema.ForOptions{
	TypeSchemas: map[reflect.Type]*jsonschema.Schema{
		reflect.TypeFor[SceneDLState](): enumOf(
			SceneDLStateVisible,
			SceneDLStateHidden,
		),
		reflect.TypeFor[SceneFlagField](): enumOf(
			SceneFlagWatchlist,
			SceneFlagFavourite,
			SceneFlagTrailerlist,
			SceneFlagNeedsUpdate,
			SceneFlagWatched,
			SceneFlagIsHidden,
			SceneFlagWishlist,
		),
		reflect.TypeFor[ActorFlagField](): enumOf(ActorFlagWatchlist, ActorFlagFavourite),
		reflect.TypeFor[TagAction]():      enumOf(TagActionAdd, TagActionRemove),
		reflect.TypeFor[FileMatchState](): enumOf(FileMatchStateAll, FileMatchStateMatched, FileMatchStateUnmatched),
		reflect.TypeFor[PlaylistType]():   enumOf(PlaylistTypeScene, PlaylistTypeActor),
		reflect.TypeFor[InternalTable]():  enumOf(InternalTableActors, InternalTableScenes),
		reflect.TypeFor[SceneFilterGroup](): enumOf(
			SceneFilterGroupAttributes,
			SceneFilterGroupCast,
			SceneFilterGroupCuepoints,
			SceneFilterGroupReleaseMonth,
			SceneFilterGroupSites,
			SceneFilterGroupTags,
			SceneFilterGroupVolumes,
			SceneFilterGroupAll,
		),
		reflect.TypeFor[ActorFilterGroup](): enumOf(
			ActorFilterGroupAttributes,
			ActorFilterGroupSites,
			ActorFilterGroupAll,
		),
		reflect.TypeFor[TagType](): enumOf(TagTypeTag, TagTypeTagGroup, TagTypeAll),
		reflect.TypeFor[TagSort](): enumOf(TagSortNameAsc, TagSortCountDesc),
		reflect.TypeFor[TagGroupAction](): enumOf(
			TagGroupActionCreate,
			TagGroupActionAdd,
			TagGroupActionRemove,
			TagGroupActionRename,
			TagGroupActionDelete,
		),
		reflect.TypeFor[AkaAction](): enumOf(AkaActionCreate, AkaActionAdd, AkaActionRemove, AkaActionDelete),
	},
}
