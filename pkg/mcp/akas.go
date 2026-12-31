package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/api"
	"github.com/xbapps/xbvr/pkg/models"
)

const (
	akaPrefix = "aka:"

	stashdbPerformerSource = "stashdb performer"

	// SQLite limits the number of parameters in a statement
	queryChunkSize = 500
)

// ---- Registration ----

func registerAkaTools(s *sdk.Server, d Deps) {
	if d.EditAka != nil {
		addTool(s, d, &sdk.Tool{
			Name: "set_actor_akas",
			Description: "Create, add to, remove from or delete aka groups. An aka group links actors that are the same person, it appears as an actor named 'aka:Name1,Name2'. Find possible matches with list_actors. " +
				"Sharing a StashDB id is evidence that actors are the same person, not proof, as studios reuse names and StashDB has mistakes. " +
				"An actor can validly have several StashDB links or be in several aka groups. If any actor in a possible match has more than one StashDB link, don't include that match in a bulk list of suggestions, check it individually. " +
				"Always show the user the proposed groups, with the actor names, ids and evidence, and wait for their approval before calling this without dry_run. Only send what they approved. " +
				"Use dry_run to check the changes and get any warnings without saving anything. Tell the user about any warnings. " +
				"Creating a group can copy a StashDB link, and details such as aliases and birth date, to members that have no link. Deleting the group does not undo that. " +
				fmt.Sprintf("Maximum of %d updates per call. Updates run in order, an update that is rejected does not stop the others, so check the status of each result.", maxGroupUpdates),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setActorAkasHandler(d))
	}
}

type AkaAction string

const (
	AkaActionCreate AkaAction = "create"
	AkaActionAdd    AkaAction = "add"
	AkaActionRemove AkaAction = "remove"
	AkaActionDelete AkaAction = "delete"
)

type AkaInput struct {
	Action       AkaAction `json:"action" jsonschema:"create, add, remove or delete. add and remove change the actors in an existing group"`
	GroupActorID uint      `json:"group_actor_id,omitempty" jsonschema:"internal database id of the group's 'aka:' actor, as returned by list_actors. Required for add, remove and delete"`
	ActorIDs     []uint    `json:"actor_ids,omitempty" jsonschema:"internal database ids of the actors. Required for create (at least 2), add and remove"`
}

type AkaInputList struct {
	AkaUpdates []AkaInput `json:"aka_updates" jsonschema:"List of aka group changes"`
	DryRun     bool       `json:"dry_run,omitempty" jsonschema:"true checks the changes and returns the result they would have, without saving. Each update is checked against the library as it is now, not after the earlier updates in the list"`
}

type AkaResult struct {
	Action       AkaAction         `json:"action"`
	Status       GroupUpdateStatus `json:"status" jsonschema:"done, dry_run (valid, not saved), rejected (nothing changed) or error (check the group, it may be partly changed)"`
	GroupActorID uint              `json:"group_actor_id,omitempty" jsonschema:"id of the group's 'aka:' actor"`
	Group        string            `json:"group,omitempty" jsonschema:"name of the group's 'aka:' actor. XBVR builds it from the members, so it can change"`
	Message      string            `json:"message,omitempty"`
	Warnings     []string          `json:"warnings,omitempty"`
	SceneCount   int               `json:"scene_count" jsonschema:"scenes with any of the members"`
	Members      []AkaMember       `json:"members,omitempty" jsonschema:"actors in the group after the change"`
}

type AkaOutput struct {
	Results []AkaResult `json:"results"`
}

// AkaEditor is the seam to the aka functions the UI uses. akaId is only used by
// delete. status is the message they return, empty if there were no problems.
type AkaEditor func(ctx context.Context, action AkaAction, akaId uint, req api.RequestEditAkaMembers) (groupActorId uint, status string, err error)

func setActorAkasHandler(d Deps) func(context.Context, *sdk.CallToolRequest, AkaInputList) (*sdk.CallToolResult, AkaOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in AkaInputList) (*sdk.CallToolResult, AkaOutput, error) {
		if err := checkUpdateCount(len(in.AkaUpdates), "aka_updates"); err != nil {
			return nil, AkaOutput{}, err
		}
		out := AkaOutput{Results: make([]AkaResult, 0, len(in.AkaUpdates))}
		for _, update := range in.AkaUpdates {
			out.Results = append(out.Results, updateAka(ctx, d, update, in.DryRun))
		}
		return nil, out, nil
	}
}

// akaPlan is a checked update: the request to send and the expected result.
type akaPlan struct {
	akaId    uint
	request  api.RequestEditAkaMembers
	group    string
	members  []AkaMember
	message  string
	warnings []string
}

func updateAka(ctx context.Context, d Deps, in AkaInput, dryRun bool) AkaResult {
	result := AkaResult{Action: in.Action, GroupActorID: in.GroupActorID}
	fail := func(status GroupUpdateStatus, err error) AkaResult {
		result.Status = status
		result.Message = err.Error()
		return result
	}

	// The API functions don't stop on an unknown group, so check everything
	// before calling them.
	plan, err := planAkaUpdate(ctx, in)
	if err != nil {
		return fail(GroupUpdateRejected, err)
	}
	result.Group = plan.group
	result.Message = plan.message
	result.Warnings = plan.warnings

	if dryRun {
		result.Status = GroupUpdateDryRun
		result.Members = plan.members
		result.SceneCount, err = countScenesWithActors(akaMemberIds(plan.members))
		if err != nil {
			return fail(GroupUpdateRejected, err)
		}
		return result
	}

	groupActorId, status, err := d.EditAka(ctx, in.Action, plan.akaId, plan.request)
	if err != nil {
		return fail(GroupUpdateError, err)
	}
	if in.Action != AkaActionCreate {
		groupActorId = in.GroupActorID
	}

	// read the group back, the API functions don't report database errors
	group, err := findAkaGroup(groupActorId)
	if err != nil {
		return fail(GroupUpdateError, err)
	}
	if in.Action == AkaActionDelete {
		if group != nil {
			return fail(GroupUpdateError, errors.New("the aka group still exists after the delete"))
		}
		result.Status = GroupUpdateDone
		return result
	}
	if group == nil {
		return fail(GroupUpdateError, errors.New(joinMessages("the aka group was not found after the update", status)))
	}
	result.GroupActorID = group.AkaActorId
	result.Group = group.ActorName
	result.Members = group.Members
	result.SceneCount, err = countScenesWithActors(akaMemberIds(group.Members))
	if err != nil {
		return fail(GroupUpdateError, err)
	}
	if !sameIds(akaMemberIds(group.Members), akaMemberIds(plan.members)) {
		return fail(GroupUpdateError, errors.New(joinMessages("the actors in the group are not what was requested, check members", status)))
	}
	// XBVR updates the scenes separately, so check they match
	linked, err := countScenesWithActors([]uint{group.AkaActorId})
	if err != nil {
		return fail(GroupUpdateError, err)
	}
	if linked != result.SceneCount {
		return fail(GroupUpdateError, errors.New(joinMessages(fmt.Sprintf("the aka group was updated, but it is on %d scenes and should be on %d. Check the XBVR log", linked, result.SceneCount), status)))
	}
	result.Status = GroupUpdateDone
	result.Message = joinMessages(result.Message, status)
	return result
}

func planAkaUpdate(ctx context.Context, in AkaInput) (akaPlan, error) {
	if in.Action == AkaActionCreate {
		if in.GroupActorID != 0 {
			return akaPlan{}, errors.New("group_actor_id is not used by create, use add to add actors to an existing group")
		}
		actors, err := resolveAkaActors(in.ActorIDs)
		if err != nil {
			return akaPlan{}, err
		}
		if len(actors) < 2 {
			return akaPlan{}, errors.New("an aka group needs at least 2 different actors")
		}
		warnings, err := akaMemberWarnings(ctx, actors, actors)
		if err != nil {
			return akaPlan{}, err
		}
		return akaPlan{
			request:  api.RequestEditAkaMembers{Actors: akaMemberNames(actors)},
			group:    akaPrefix + strings.Join(akaMemberNames(actors), ","),
			members:  actors,
			warnings: warnings,
		}, nil
	}

	if in.GroupActorID == 0 {
		return akaPlan{}, fmt.Errorf("group_actor_id is required for %s", in.Action)
	}
	group, err := findAkaGroup(in.GroupActorID)
	if err != nil {
		return akaPlan{}, err
	}
	if group == nil {
		return akaPlan{}, fmt.Errorf("actor %d is not an aka group, use list_actors with the 'Aka Group' attribute to find it", in.GroupActorID)
	}
	plan := akaPlan{akaId: group.ID, group: group.ActorName}

	switch in.Action {
	case AkaActionAdd, AkaActionRemove:
		if !strings.HasPrefix(group.ActorName, akaPrefix) {
			// these API functions find the group from the prefix on its name
			return akaPlan{}, fmt.Errorf("the aka group's actor is named %q, it must start with %q to be updated", group.ActorName, akaPrefix)
		}
		actors, err := resolveAkaActors(in.ActorIDs)
		if err != nil {
			return akaPlan{}, err
		}
		current := akaMemberIds(group.Members)
		var changes []AkaMember
		var skipped []string
		if in.Action == AkaActionAdd {
			for _, actor := range actors {
				if slices.Contains(current, actor.ID) {
					skipped = append(skipped, actor.Name)
				} else {
					changes = append(changes, actor)
				}
			}
			if len(changes) == 0 {
				return akaPlan{}, errors.New("all of the actors are already in this group")
			}
			if len(skipped) > 0 {
				plan.message = "already in this group: " + strings.Join(skipped, ", ")
			}
			plan.members = append(slices.Clone(group.Members), changes...)
			plan.warnings, err = akaMemberWarnings(ctx, changes, plan.members)
		} else {
			for _, actor := range actors {
				if !slices.Contains(current, actor.ID) {
					skipped = append(skipped, actor.Name)
				}
			}
			if len(skipped) > 0 {
				return akaPlan{}, fmt.Errorf("not in this group: %s", strings.Join(skipped, ", "))
			}
			changes = actors
			for _, member := range group.Members {
				if !slices.Contains(akaMemberIds(actors), member.ID) {
					plan.members = append(plan.members, member)
				}
			}
			if len(plan.members) < 2 {
				return akaPlan{}, errors.New("an aka group needs at least 2 actors, delete the group instead")
			}
			plan.warnings, err = leftoverLinkWarnings(ctx, group.AkaActorId, plan.members)
		}
		if err != nil {
			return akaPlan{}, err
		}
		plan.request = api.RequestEditAkaMembers{Actors: append([]string{group.ActorName}, akaMemberNames(changes)...)}
		return plan, nil

	case AkaActionDelete:
		var members []string
		for _, member := range group.Members {
			members = append(members, describeAkaMember(member))
		}
		plan.message = "actors in the group before the delete: " + strings.Join(members, ", ")
		plan.warnings, err = leftoverLinkWarnings(ctx, group.AkaActorId, nil)
		return plan, err
	}
	return akaPlan{}, fmt.Errorf("unknown action %q", in.Action)
}

// resolveAkaActors finds every actor or returns an error listing the ones not
// found. The result is in XBVR's aka name order, most scenes first.
func resolveAkaActors(ids []uint) ([]AkaMember, error) {
	if len(ids) == 0 {
		return nil, errors.New("actor_ids must not be empty")
	}
	found, err := findActors(ids)
	if err != nil {
		return nil, err
	}
	var actors []AkaMember
	var missing []string
	for _, id := range ids {
		actor, ok := found[id]
		if !ok {
			missing = append(missing, fmt.Sprint(id))
			continue
		}
		if strings.HasPrefix(actor.Name, akaPrefix) {
			return nil, fmt.Errorf("%s is an aka group, a group can only contain normal actors", describeAkaMember(actor))
		}
		if !slices.Contains(akaMemberIds(actors), id) {
			actors = append(actors, actor)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("actor ids not found: %s", strings.Join(missing, ", "))
	}
	slices.SortStableFunc(actors, func(a, b AkaMember) int { return b.Count - a.Count })
	return actors, nil
}

// akaMemberWarnings lists things worth checking about the actors being added.
// They are all valid, so none of them block the update.
func akaMemberWarnings(ctx context.Context, added []AkaMember, members []AkaMember) ([]string, error) {
	links, err := QueryActorLinks(ctx, akaMemberIds(members))
	if err != nil {
		return nil, err
	}
	var warnings []string
	anyLinked := false
	for _, member := range members {
		anyLinked = anyLinked || len(links[member.ID].StashdbLinks) > 0
	}
	for _, actor := range added {
		l := links[actor.ID]
		for _, group := range l.AkaGroups {
			warnings = append(warnings, fmt.Sprintf("%s is also in %s (%d)", describeAkaMember(actor), group.Name, group.GroupActorID))
		}
		if len(l.StashdbLinks) > 1 {
			warnings = append(warnings, fmt.Sprintf("%s has %d StashDB links, check it is the same person", describeAkaMember(actor), len(l.StashdbLinks)))
		}
		if len(l.StashdbLinks) == 0 && anyLinked {
			warnings = append(warnings, fmt.Sprintf("%s has no StashDB link, XBVR may copy one, and its details, from another member", describeAkaMember(actor)))
		}
	}
	return warnings, nil
}

// leftoverLinkWarnings lists StashDB links on the "aka:" actor that none of the
// remaining members have. XBVR leaves these in place. After a delete there are
// no remaining members, so it lists them all.
func leftoverLinkWarnings(ctx context.Context, groupActorId uint, remaining []AkaMember) ([]string, error) {
	links, err := QueryActorLinks(ctx, append(akaMemberIds(remaining), groupActorId))
	if err != nil {
		return nil, err
	}
	memberLinks := map[string]bool{}
	for _, member := range remaining {
		for _, link := range links[member.ID].StashdbLinks {
			memberLinks[link.StashdbID] = true
		}
	}
	var warnings []string
	for _, link := range links[groupActorId].StashdbLinks {
		if !memberLinks[link.StashdbID] {
			warnings = append(warnings, fmt.Sprintf("the group's actor %d keeps its link to StashDB performer %s, which no remaining member has. "+
				"If the user agrees, remove it after this update with unlink_external_reference (internalTable actors, internalDbId %d, externalSource '%s')",
				groupActorId, link.StashdbID, groupActorId, stashdbPerformerSource))
		}
	}
	return warnings, nil
}

// ---- Helpers ----

func akaMemberIds(members []AkaMember) []uint {
	ids := make([]uint, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.ID)
	}
	return ids
}

func akaMemberNames(members []AkaMember) []string {
	names := make([]string, 0, len(members))
	for _, m := range members {
		names = append(names, m.Name)
	}
	return names
}

func describeAkaMember(member AkaMember) string {
	return fmt.Sprintf("%s (%d)", member.Name, member.ID)
}

// ---- Queries ----

// Read only, for data the existing model functions don't return, or would need
// several queries per actor to get. All updates go through the pkg/api functions
// the UI uses.

type AkaGroupRef struct {
	GroupActorID uint   `json:"group_actor_id"`
	Name         string `json:"name"`
}

type AkaMember struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type StashDBLink struct {
	StashdbID string `json:"stashdb_id"`
	MatchType int    `json:"match_type"`
}

type ActorLinks struct {
	AkaGroups    []AkaGroupRef // aka groups the actor belongs to
	AkaMembers   []AkaMember   // members, if the actor is an "aka:" actor
	StashdbLinks []StashDBLink
}

// QueryActorLinks reads the aka groups, aka members and StashDB links for a
// page of actors, so they don't need a lookup per actor.
func QueryActorLinks(ctx context.Context, actorIds []uint) (map[uint]ActorLinks, error) {
	db, err := models.GetCommonDB()
	if err != nil {
		return nil, err
	}

	out := make(map[uint]ActorLinks, len(actorIds))
	err = forEachChunk(actorIds, func(ids []uint) error {
		var groups []struct {
			ActorId      uint
			GroupActorId uint
			Name         string
		}
		err := db.Raw("select aa.actor_id, a.aka_actor_id as group_actor_id, ga.name "+
			"from actor_akas aa "+
			"join akas a on a.id = aa.aka_id "+
			"join actors ga on ga.id = a.aka_actor_id "+
			"where aa.actor_id in (?) order by ga.name", ids).Scan(&groups).Error
		if err != nil {
			return err
		}
		for _, g := range groups {
			links := out[g.ActorId]
			links.AkaGroups = append(links.AkaGroups, AkaGroupRef{GroupActorID: g.GroupActorId, Name: g.Name})
			out[g.ActorId] = links
		}

		var members []struct {
			GroupActorId uint
			ActorId      uint
			Name         string
			SceneCount   int
		}
		err = db.Raw("select a.aka_actor_id as group_actor_id, m.id as actor_id, m.name, m.`count` as scene_count "+
			"from akas a "+
			"join actor_akas aa on aa.aka_id = a.id "+
			"join actors m on m.id = aa.actor_id "+
			"where a.aka_actor_id in (?) order by m.`count` desc, m.name", ids).Scan(&members).Error
		if err != nil {
			return err
		}
		for _, m := range members {
			links := out[m.GroupActorId]
			links.AkaMembers = append(links.AkaMembers, AkaMember{ID: m.ActorId, Name: m.Name, Count: m.SceneCount})
			out[m.GroupActorId] = links
		}

		var stash []struct {
			InternalDbId uint
			ExternalId   string
			MatchType    int
		}
		err = db.Raw("select internal_db_id, external_id, match_type from external_reference_links "+
			"where internal_table = 'actors' and external_source = ? and internal_db_id in (?) order by id",
			stashdbPerformerSource, ids).Scan(&stash).Error
		if err != nil {
			return err
		}
		for _, s := range stash {
			links := out[s.InternalDbId]
			links.StashdbLinks = append(links.StashdbLinks, StashDBLink{StashdbID: s.ExternalId, MatchType: s.MatchType})
			out[s.InternalDbId] = links
		}
		return nil
	})
	return out, err
}

// findActors looks up actors by id. Ids that are not found are left out.
func findActors(ids []uint) (map[uint]AkaMember, error) {
	db, err := models.GetCommonDB()
	if err != nil {
		return nil, err
	}
	out := make(map[uint]AkaMember, len(ids))
	err = forEachChunk(ids, func(chunk []uint) error {
		var rows []AkaMember
		if err := db.Raw("select id, name, `count` from actors where id in (?)", chunk).Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			out[row.ID] = row
		}
		return nil
	})
	return out, err
}

type akaGroupRecord struct {
	ID         uint
	AkaActorId uint
	ActorName  string      // the "aka:" actor's name
	Members    []AkaMember `gorm:"-"`
}

// findAkaGroup finds a group from the id of its "aka:" actor. It returns nil if
// the actor is not an aka group.
func findAkaGroup(groupActorId uint) (*akaGroupRecord, error) {
	db, err := models.GetCommonDB()
	if err != nil {
		return nil, err
	}
	var groups []akaGroupRecord
	err = db.Raw("select a.id, a.aka_actor_id, ga.name as actor_name from akas a join actors ga on ga.id = a.aka_actor_id where a.aka_actor_id = ? limit 1", groupActorId).
		Scan(&groups).Error
	if err != nil || len(groups) == 0 {
		return nil, err
	}
	group := groups[0]
	err = db.Raw("select m.id, m.name, m.`count` from actor_akas aa join actors m on m.id = aa.actor_id where aa.aka_id = ? order by m.`count` desc, m.name", group.ID).
		Scan(&group.Members).Error
	return &group, err
}

// countScenesWithActors counts the scenes with any of the actors. Hidden scenes
// are included, the same as the count on an actor.
func countScenesWithActors(actorIds []uint) (int, error) {
	if len(actorIds) == 0 {
		return 0, nil
	}
	db, err := models.GetCommonDB()
	if err != nil {
		return 0, err
	}
	total := 0
	err = db.Table("scene_cast").
		Joins("join scenes on scenes.id = scene_cast.scene_id and scenes.deleted_at is null").
		Where("scene_cast.actor_id in (?)", actorIds).
		Select("count(distinct scene_cast.scene_id)").
		Count(&total).Error
	return total, err
}

func forEachChunk[T any](items []T, fn func(chunk []T) error) error {
	for len(items) > 0 {
		n := min(len(items), queryChunkSize)
		if err := fn(items[:n]); err != nil {
			return err
		}
		items = items[n:]
	}
	return nil
}
