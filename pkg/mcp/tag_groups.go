package mcp

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jinzhu/gorm"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xbapps/xbvr/pkg/api"
	"github.com/xbapps/xbvr/pkg/models"
)

const tagGroupPrefix = "tag group:"

// keep calls to a size that is easy to review, and that finishes in a reasonable time
const maxGroupUpdates = 25

// ---- Registration ----

func registerTagTools(s *sdk.Server, d Deps) {
	if d.ListTags != nil {
		addTool(s, d, &sdk.Tool{
			Name: "list_tags",
			Description: "List or search tags, with their scene counts and the tag groups they belong to. " +
				"A tag group is a user defined group of similar tags, eg brunette, brunet and brown hair. It appears as a tag starting with 'tag group:'. " +
				"Tags come from the scraped sites, so group similar tags rather than editing them on scenes. " +
				"To suggest a group for a topic, eg Brunettes, search with several nameFilter values covering different spellings, plurals, abbreviations and synonyms, " +
				"then drop any matches that mean something else. Also check with type tag_group whether a suitable group already exists. " +
				"Use `fields` to limit output. Available fields: " + strings.Join(tagProj.Names(), ", "),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: true},
		}, listTagsHandler(d))
	}
	if d.EditTagGroup != nil && d.UpdateTagGroupScenes != nil {
		addTool(s, d, &sdk.Tool{
			Name: "set_tag_groups",
			Description: "Create, add to, remove from, rename or delete tag groups. " +
				"The user does not need to list the tags. If they ask for a group by topic, find the matching tags with list_tags. " +
				"Always show the user the proposed groups, with the exact tags and scene counts, and wait for their approval before calling this without dry_run. Only send what they approved. " +
				"Use dry_run to check the changes and get the number of scenes in each group without saving anything. " +
				"XBVR adds the tag group to the matching scenes automatically. " +
				fmt.Sprintf("Maximum of %d updates per call. Updates run in order, an update that is rejected does not stop the others, so check the status of each result.", maxGroupUpdates),
			Annotations: &sdk.ToolAnnotations{ReadOnlyHint: false},
		}, setTagGroupsHandler(d))
	}
}

// ---- List tags ----

type TagType string

const (
	TagTypeTag      TagType = "tag"
	TagTypeTagGroup TagType = "tag_group"
	TagTypeAll      TagType = "all"
)

type TagSort string

const (
	TagSortNameAsc   TagSort = "name_asc"
	TagSortCountDesc TagSort = "count_desc"
)

type TagLister func(ctx context.Context, q TagQuery) (total int, tags []TagRecord, err error)

type ListTagsInput struct {
	Fields     []string `json:"fields,omitempty" jsonschema:"Fields to return per tag. Defaults to id, name and count, plus tag_groups for tags and members for tag groups. id is always included."`
	NameFilter []string `json:"nameFilter,omitempty" jsonschema:"One or more partial tag names. Returns tags containing any of them, eg brunet, brown hair, dark hair"`
	Type       TagType  `json:"type,omitempty" jsonschema:"tag (default) for normal tags, tag_group for tag groups, or all"`
	Grouped    *bool    `json:"grouped,omitempty" jsonschema:"true for tags already in a tag group, false for tags not in one. Omit for both"`
	MinCount   *int     `json:"min_count,omitempty" jsonschema:"minimum scene count (default 1, or 0 for type tag_group). Use 0 to include tags with no scenes"`
	Sort       TagSort  `json:"sort,omitempty" jsonschema:"name_asc (default) or count_desc"`
	Limit      *int     `json:"limit,omitempty" jsonschema:"total number of tags to return (default 100, max 1000000)"`
	Offset     *int     `json:"offset,omitempty" jsonschema:"starting offset for reading tags"`
}

func listTagsHandler(d Deps) func(context.Context, *sdk.CallToolRequest, ListTagsInput) (*sdk.CallToolResult, ListOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in ListTagsInput) (*sdk.CallToolResult, ListOutput, error) {
		requested := in.Fields
		if len(requested) == 0 {
			switch in.Type {
			case TagTypeTagGroup:
				requested = []string{"name", "count", "members"}
			case TagTypeAll:
				requested = []string{"name", "count", "tag_groups", "members"}
			}
		}
		// Validate fields first so a bad request never reaches the database.
		fields, err := tagProj.Resolve(requested)
		if err != nil {
			return nil, ListOutput{ResponseMsg: err.Error()}, err
		}

		minCount := 1
		if in.Type == TagTypeTagGroup {
			minCount = 0 // still list groups with no scenes
		}
		if in.MinCount != nil {
			minCount = *in.MinCount
		}
		limit, offset := clampPaging(in.Limit, in.Offset, defaultLimit)

		total, tags, err := d.ListTags(ctx, TagQuery{
			NameFilter: in.NameFilter,
			Type:       in.Type,
			Grouped:    in.Grouped,
			MinCount:   minCount,
			Sort:       in.Sort,
			Limit:      limit,
			Offset:     offset,
		})
		if err != nil {
			return nil, ListOutput{}, fmt.Errorf("list tags: %w", err)
		}

		return nil, ListOutput{
			Total:   total,
			Offset:  offset,
			Limit:   limit,
			HasMore: offset+len(tags) < total,
			Items:   tagProj.ProjectAll(tags, fields),
		}, nil
	}
}

// ---- Set tag groups ----

type TagGroupAction string

const (
	TagGroupActionCreate TagGroupAction = "create"
	TagGroupActionAdd    TagGroupAction = "add"
	TagGroupActionRemove TagGroupAction = "remove"
	TagGroupActionRename TagGroupAction = "rename"
	TagGroupActionDelete TagGroupAction = "delete"
)

type TagGroupInput struct {
	Action  TagGroupAction `json:"action" jsonschema:"create, add, remove, rename or delete. add and remove change the tags in an existing group"`
	Group   string         `json:"group" jsonschema:"tag group name, with or without the 'tag group:' prefix"`
	Tags    []string       `json:"tags,omitempty" jsonschema:"exact tag names, as returned by list_tags. Required for create (at least 2), add and remove"`
	NewName string         `json:"new_name,omitempty" jsonschema:"the new group name, only used by rename"`
}

type TagGroupInputList struct {
	GroupUpdates []TagGroupInput `json:"group_updates" jsonschema:"List of tag group changes"`
	DryRun       bool            `json:"dry_run,omitempty" jsonschema:"true checks the changes and returns the result they would have, without saving. Each update is checked against the library as it is now, not after the earlier updates in the list"`
}

type GroupUpdateStatus string

const (
	GroupUpdateDone     GroupUpdateStatus = "done"
	GroupUpdateDryRun   GroupUpdateStatus = "dry_run"
	GroupUpdateRejected GroupUpdateStatus = "rejected" // failed a check, nothing was changed
	GroupUpdateError    GroupUpdateStatus = "error"    // failed while updating, may be partly changed
)

type TagGroupResult struct {
	Action     TagGroupAction    `json:"action"`
	Status     GroupUpdateStatus `json:"status" jsonschema:"done, dry_run (valid, not saved), rejected (nothing changed) or error (check the group, it may be partly changed)"`
	Group      string            `json:"group"`
	Message    string            `json:"message,omitempty"`
	SceneCount int               `json:"scene_count" jsonschema:"scenes with any of the member tags"`
	Members    []TagMember       `json:"members,omitempty" jsonschema:"tags in the group after the change"`
}

type TagGroupOutput struct {
	Results []TagGroupResult `json:"results"`
}

// TagGroupEditor is the seam to the tag group functions the UI uses. status is
// the message they return, empty if there were no problems. It does not update the
// scenes, call TagGroupScenesUpdater after the last change.
type TagGroupEditor func(ctx context.Context, action TagGroupAction, req api.RequestEditTagGroupMembers) (status string, err error)

// TagGroupScenesUpdater updates the scenes for every tag group in the library.
type TagGroupScenesUpdater func(ctx context.Context)

func setTagGroupsHandler(d Deps) func(context.Context, *sdk.CallToolRequest, TagGroupInputList) (*sdk.CallToolResult, TagGroupOutput, error) {
	return func(ctx context.Context, _ *sdk.CallToolRequest, in TagGroupInputList) (*sdk.CallToolResult, TagGroupOutput, error) {
		if err := checkUpdateCount(len(in.GroupUpdates), "group_updates"); err != nil {
			return nil, TagGroupOutput{}, err
		}
		out := TagGroupOutput{Results: make([]TagGroupResult, 0, len(in.GroupUpdates))}
		for _, update := range in.GroupUpdates {
			out.Results = append(out.Results, updateTagGroup(ctx, d, update, in.DryRun))
		}
		if tagGroupScenesChanged(out.Results) {
			d.UpdateTagGroupScenes(ctx)
			checkTagGroupScenes(out.Results)
		}
		return nil, out, nil
	}
}

// tagGroupScenesChanged reports if any of the updates could change which scenes
// are in a tag group. A failed update may have been partly made, so it counts.
func tagGroupScenesChanged(results []TagGroupResult) bool {
	return slices.ContainsFunc(results, func(r TagGroupResult) bool {
		return r.Action != TagGroupActionRename && (r.Status == GroupUpdateDone || r.Status == GroupUpdateError)
	})
}

// checkTagGroupScenes checks the scenes were updated, as XBVR only logs an error
// if that fails. Any groups that don't match are changed to an error.
func checkTagGroupScenes(results []TagGroupResult) {
	for i := range results {
		result := &results[i]
		if result.Status != GroupUpdateDone || result.Action == TagGroupActionRename || result.Action == TagGroupActionDelete {
			continue
		}
		fail := func(message string) {
			result.Status = GroupUpdateError
			result.Message = joinMessages(message, result.Message)
		}

		group, err := findTagGroup(result.Group)
		if err != nil {
			fail(err.Error())
			continue
		}
		if group == nil {
			continue // renamed or deleted by a later update in the same call
		}
		expected, err := countScenesWithTags(tagMemberIds(group.Members))
		if err != nil {
			fail(err.Error())
			continue
		}
		tagged, err := countScenesWithTags([]uint{group.TagGroupTagId})
		if err != nil {
			fail(err.Error())
			continue
		}
		if tagged != expected {
			fail(fmt.Sprintf("the tag group was updated, but it is on %d scenes and should be on %d. Check the XBVR log", tagged, expected))
		}
	}
}

func checkUpdateCount(count int, name string) error {
	if count == 0 {
		return fmt.Errorf("%s must not be empty", name)
	}
	if count > maxGroupUpdates {
		return fmt.Errorf("%s has %d entries, the maximum is %d per call", name, count, maxGroupUpdates)
	}
	return nil
}

// tagGroupPlan is a checked update: the request to send and the expected result.
type tagGroupPlan struct {
	request api.RequestEditTagGroupMembers
	name    string // the group name after the change
	members []TagMember
	message string
}

func updateTagGroup(ctx context.Context, d Deps, in TagGroupInput, dryRun bool) TagGroupResult {
	result := TagGroupResult{Action: in.Action, Group: cleanTagGroupName(in.Group)}
	fail := func(status GroupUpdateStatus, err error) TagGroupResult {
		result.Status = status
		result.Message = err.Error()
		return result
	}

	// The API functions don't stop on an unknown group, a duplicate name or an
	// unknown tag, so check everything before calling them.
	plan, err := planTagGroupUpdate(in)
	if err != nil {
		return fail(GroupUpdateRejected, err)
	}
	result.Group = plan.name
	result.Message = plan.message

	if dryRun {
		result.Status = GroupUpdateDryRun
		result.Members = plan.members
		result.SceneCount, err = countScenesWithTags(tagMemberIds(plan.members))
		if err != nil {
			return fail(GroupUpdateRejected, err)
		}
		return result
	}

	status, err := d.EditTagGroup(ctx, in.Action, plan.request)
	if err != nil {
		return fail(GroupUpdateError, err)
	}

	// read the group back, the API functions don't report database errors
	group, err := findTagGroup(plan.name)
	if err != nil {
		return fail(GroupUpdateError, err)
	}
	if in.Action == TagGroupActionDelete {
		if group != nil {
			return fail(GroupUpdateError, errors.New("the tag group still exists after the delete"))
		}
		result.Status = GroupUpdateDone
		return result
	}
	if group == nil {
		return fail(GroupUpdateError, errors.New(joinMessages("the tag group was not found after the update", status)))
	}
	result.Members = group.Members
	result.SceneCount, err = countScenesWithTags(tagMemberIds(group.Members))
	if err != nil {
		return fail(GroupUpdateError, err)
	}
	if !sameIds(tagMemberIds(group.Members), tagMemberIds(plan.members)) {
		return fail(GroupUpdateError, errors.New(joinMessages("the tags in the group are not what was requested, check members", status)))
	}
	result.Status = GroupUpdateDone
	if status != "" {
		result.Message = joinMessages(result.Message, status)
	}
	return result
}

func planTagGroupUpdate(in TagGroupInput) (tagGroupPlan, error) {
	name := cleanTagGroupName(in.Group)
	if name == "" {
		return tagGroupPlan{}, errors.New("group must not be empty")
	}
	group, err := findTagGroup(name)
	if err != nil {
		return tagGroupPlan{}, err
	}

	if in.Action == TagGroupActionCreate {
		if group != nil {
			return tagGroupPlan{}, fmt.Errorf("tag group %q already exists, use add to add tags to it", name)
		}
		if err := checkTagGroupTagUnused(name); err != nil {
			return tagGroupPlan{}, err
		}
		tags, err := resolveTags(in.Tags)
		if err != nil {
			return tagGroupPlan{}, err
		}
		if len(tags) < 2 {
			return tagGroupPlan{}, errors.New("a tag group needs at least 2 different tags")
		}
		return tagGroupPlan{
			request: api.RequestEditTagGroupMembers{Name: name, Tags: tagMemberNames(tags)},
			name:    name,
			members: tags,
		}, nil
	}

	if group == nil {
		return tagGroupPlan{}, fmt.Errorf("tag group %q not found, use list_tags with type tag_group to find it", name)
	}

	switch in.Action {
	case TagGroupActionAdd, TagGroupActionRemove:
		// these API functions find the group from the name of its tag
		groupTag := tagGroupPrefix + group.Name
		found, err := findTags([]string{groupTag})
		if err != nil {
			return tagGroupPlan{}, err
		}
		if len(found) == 0 || found[0].ID != group.TagGroupTagId {
			return tagGroupPlan{}, fmt.Errorf("the tag %q does not belong to this tag group, so it can't be updated", groupTag)
		}

		tags, err := resolveTags(in.Tags)
		if err != nil {
			return tagGroupPlan{}, err
		}
		var changes, members []TagMember
		var skipped []string
		if in.Action == TagGroupActionAdd {
			for _, tag := range tags {
				if slices.Contains(tagMemberIds(group.Members), tag.ID) {
					skipped = append(skipped, tag.Name)
				} else {
					changes = append(changes, tag)
				}
			}
			if len(changes) == 0 {
				return tagGroupPlan{}, errors.New("all of the tags are already in this group")
			}
			members = append(slices.Clone(group.Members), changes...)
		} else {
			for _, tag := range tags {
				if !slices.Contains(tagMemberIds(group.Members), tag.ID) {
					skipped = append(skipped, tag.Name)
				}
			}
			if len(skipped) > 0 {
				return tagGroupPlan{}, fmt.Errorf("not in this group: %s", strings.Join(skipped, ", "))
			}
			changes = tags
			for _, member := range group.Members {
				if !slices.Contains(tagMemberIds(tags), member.ID) {
					members = append(members, member)
				}
			}
			if len(members) < 2 {
				return tagGroupPlan{}, errors.New("a tag group needs at least 2 tags, delete the group instead")
			}
		}

		plan := tagGroupPlan{
			request: api.RequestEditTagGroupMembers{Tags: append([]string{groupTag}, tagMemberNames(changes)...)},
			name:    group.Name,
			members: members,
		}
		if len(skipped) > 0 {
			plan.message = "already in this group: " + strings.Join(skipped, ", ")
		}
		return plan, nil

	case TagGroupActionRename:
		newName := cleanTagGroupName(in.NewName)
		if newName == "" {
			return tagGroupPlan{}, errors.New("new_name is required for rename")
		}
		existing, err := findTagGroup(newName)
		if err != nil {
			return tagGroupPlan{}, err
		}
		if existing != nil {
			return tagGroupPlan{}, fmt.Errorf("tag group %q already exists", newName)
		}
		if err := checkTagGroupTagUnused(newName); err != nil {
			return tagGroupPlan{}, err
		}
		return tagGroupPlan{
			request: api.RequestEditTagGroupMembers{Name: newName, Tags: []string{tagGroupPrefix + group.Name}},
			name:    newName,
			members: group.Members,
			message: fmt.Sprintf("renamed from %q", group.Name),
		}, nil

	case TagGroupActionDelete:
		return tagGroupPlan{
			request: api.RequestEditTagGroupMembers{Name: group.Name},
			name:    group.Name,
			message: "tags in the group before the delete: " + strings.Join(tagMemberNames(group.Members), ", "),
		}, nil
	}
	return tagGroupPlan{}, fmt.Errorf("unknown action %q", in.Action)
}

// cleanTagGroupName matches how the API stores names: trimmed and lower case,
// without the prefix.
func cleanTagGroupName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	return strings.TrimSpace(strings.TrimPrefix(name, tagGroupPrefix))
}

// checkTagGroupTagUnused stops a second "tag group:" tag being created with the
// same name, as the API functions would then pick the wrong one.
func checkTagGroupTagUnused(name string) error {
	found, err := findTags([]string{tagGroupPrefix + name})
	if err != nil {
		return err
	}
	if len(found) > 0 {
		return fmt.Errorf("a tag named %q already exists but has no tag group, choose another name", found[0].Name)
	}
	return nil
}

// resolveTags finds every tag or returns an error listing the ones not found.
func resolveTags(names []string) ([]TagMember, error) {
	if len(names) == 0 {
		return nil, errors.New("tags must not be empty")
	}
	var tags []TagMember
	var missing []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		if strings.HasPrefix(strings.ToLower(name), tagGroupPrefix) {
			return nil, fmt.Errorf("%q is a tag group, a group can only contain normal tags", name)
		}
		found, err := findTags([]string{name})
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			missing = append(missing, name)
			continue
		}
		if !slices.Contains(tagMemberIds(tags), found[0].ID) {
			tags = append(tags, found[0])
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("tags not found: %s. Use the exact names from list_tags", strings.Join(missing, ", "))
	}
	return tags, nil
}

// ---- Helpers ----

func tagMemberIds(tags []TagMember) []uint {
	ids := make([]uint, 0, len(tags))
	for _, t := range tags {
		ids = append(ids, t.ID)
	}
	return ids
}

func tagMemberNames(tags []TagMember) []string {
	names := make([]string, 0, len(tags))
	for _, t := range tags {
		names = append(names, t.Name)
	}
	return names
}

func sameIds(a, b []uint) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func joinMessages(messages ...string) string {
	var used []string
	for _, m := range messages {
		if m != "" {
			used = append(used, m)
		}
	}
	return strings.Join(used, "; ")
}

// ---- Queries ----

// Read only, for data the existing model functions don't return. All updates go
// through the pkg/api functions the UI uses.

type TagQuery struct {
	NameFilter []string
	Type       TagType
	Grouped    *bool
	MinCount   int
	Sort       TagSort
	Limit      int
	Offset     int
}

type TagMember struct {
	ID    uint   `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type TagRecord struct {
	ID        uint        `json:"id"`
	Name      string      `json:"name"`
	Count     int         `json:"count"`
	TagGroups []string    `json:"tag_groups"`
	Members   []TagMember `json:"members"`
}

func QueryTags(ctx context.Context, q TagQuery) (int, []TagRecord, error) {
	db, err := models.GetCommonDB()
	if err != nil {
		return 0, nil, err
	}

	tx := db.Table("tags")
	switch q.Type {
	case TagTypeAll:
	case TagTypeTagGroup:
		tx = tx.Where("tags.name like ?", tagGroupPrefix+"%")
	default:
		tx = tx.Where("tags.name not like ?", tagGroupPrefix+"%")
	}

	var nameSQL []string
	var nameArgs []interface{}
	for _, name := range q.NameFilter {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" {
			continue
		}
		nameSQL = append(nameSQL, "tags.name like ?")
		nameArgs = append(nameArgs, "%"+name+"%")
	}
	if len(nameSQL) > 0 {
		tx = tx.Where("("+strings.Join(nameSQL, " or ")+")", nameArgs...)
	}

	if q.Grouped != nil {
		inGroup := "(select count(*) from tag_group_tags tgt where tgt.tag_id = tags.id)"
		if *q.Grouped {
			tx = tx.Where(inGroup + " > 0")
		} else {
			tx = tx.Where(inGroup + " = 0")
		}
	}
	if q.MinCount > 0 {
		tx = tx.Where("tags.`count` >= ?", q.MinCount)
	}

	total := 0
	if err := tx.Count(&total).Error; err != nil {
		return 0, nil, err
	}

	order := "tags.name, tags.id"
	if q.Sort == TagSortCountDesc {
		order = "tags.`count` desc, tags.name, tags.id"
	}
	var rows []TagMember
	err = tx.Select("tags.id, tags.name, tags.`count`").
		Order(order).
		Limit(q.Limit).
		Offset(q.Offset).
		Scan(&rows).Error
	if err != nil {
		return 0, nil, err
	}

	links, err := readTagGroupLinks()
	if err != nil {
		return 0, nil, err
	}
	groupsForTag := map[uint][]string{}
	membersForGroup := map[uint][]TagMember{}
	for _, l := range links {
		groupsForTag[l.TagId] = append(groupsForTag[l.TagId], l.GroupName)
		membersForGroup[l.GroupTagId] = append(membersForGroup[l.GroupTagId], TagMember{ID: l.TagId, Name: l.TagName, Count: l.TagCount})
	}

	tags := make([]TagRecord, 0, len(rows))
	for _, row := range rows {
		tag := TagRecord{ID: row.ID, Name: row.Name, Count: row.Count, TagGroups: []string{}, Members: []TagMember{}}
		if groups, ok := groupsForTag[row.ID]; ok {
			tag.TagGroups = groups
		}
		if members, ok := membersForGroup[row.ID]; ok {
			tag.Members = members
		}
		tags = append(tags, tag)
	}
	return total, tags, nil
}

type tagGroupLink struct {
	GroupName  string
	GroupTagId uint
	TagId      uint
	TagName    string
	TagCount   int
}

func readTagGroupLinks() ([]tagGroupLink, error) {
	db, err := models.GetCommonDB()
	if err != nil {
		return nil, err
	}
	var links []tagGroupLink
	err = db.Raw("select tg.name as group_name, tg.tag_group_tag_id as group_tag_id, t.id as tag_id, t.name as tag_name, t.`count` as tag_count " +
		"from tag_groups tg " +
		"join tag_group_tags tgt on tgt.tag_group_id = tg.id " +
		"join tags t on t.id = tgt.tag_id " +
		"order by tg.name, t.name").Scan(&links).Error
	return links, err
}

// findTags looks up tags by exact name. Names that are not found are left out.
func findTags(names []string) ([]TagMember, error) {
	db, err := models.GetCommonDB()
	if err != nil {
		return nil, err
	}
	var found []TagMember
	for _, name := range names {
		// one at a time, picking the first match, the same as pkg/api does
		var rows []TagMember
		err := db.Raw("select id, name, `count` from tags where name = ? order by id limit 1", name).Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		found = append(found, rows...)
	}
	return found, nil
}

type tagGroupRecord struct {
	Name          string
	TagGroupTagId uint
	Members       []TagMember
}

// findTagGroup returns nil if there is no group with this name.
func findTagGroup(name string) (*tagGroupRecord, error) {
	var tagGroup models.TagGroup
	err := tagGroup.GetIfExistByName(name)
	if gorm.IsRecordNotFoundError(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	group := tagGroupRecord{Name: tagGroup.Name, TagGroupTagId: tagGroup.TagGroupTagId}
	for _, tag := range tagGroup.Tags {
		group.Members = append(group.Members, TagMember{ID: tag.ID, Name: tag.Name, Count: tag.Count})
	}
	slices.SortFunc(group.Members, func(a, b TagMember) int { return strings.Compare(a.Name, b.Name) })
	return &group, nil
}

// countScenesWithTags counts the scenes with any of the tags. Hidden scenes are
// included, the same as the count on a tag.
func countScenesWithTags(tagIds []uint) (int, error) {
	if len(tagIds) == 0 {
		return 0, nil
	}
	db, err := models.GetCommonDB()
	if err != nil {
		return 0, err
	}
	total := 0
	err = db.Table("scene_tags").
		Joins("join scenes on scenes.id = scene_tags.scene_id and scenes.deleted_at is null").
		Where("scene_tags.tag_id in (?)", tagIds).
		Select("count(distinct scene_tags.scene_id)").
		Count(&total).Error
	return total, err
}
