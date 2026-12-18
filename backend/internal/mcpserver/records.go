package mcpserver

import (
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

func categories(c call, _ struct{}) (any, error) {
	tags, err := c.Repos.Tags.GetAll(c, c.GID)
	if err != nil {
		return nil, err
	}
	types, err := c.Repos.EntityTypes.GetAll(c, c.GID)
	if err != nil {
		return nil, err
	}
	templates, err := c.Repos.EntityTemplates.GetAll(c, c.GID)
	if err != nil {
		return nil, err
	}
	return object{"tags": tags, "categories": types, "templates": templates}, nil
}

func unique[T any](list []T, ref string, identity func(T) (uuid.UUID, string)) (T, error) {
	var zero, match T
	var ids []uuid.UUID
	for _, v := range list {
		id, name := identity(v)
		if id.String() == ref || strings.EqualFold(name, ref) {
			ids = append(ids, id)
			match = v
		}
	}
	if len(ids) != 1 {
		return zero, problem("Expected one match for %q. Matching IDs %v. Use list_categories to choose an ID.", ref, ids)
	}
	return match, nil
}
func tagIdentity(t repo.TagSummary) (uuid.UUID, string)         { return t.ID, t.Name }
func typeIdentity(t repo.EntityTypeSummary) (uuid.UUID, string) { return t.ID, t.Name }
func (c call) tagIDs(refs []string) ([]uuid.UUID, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	tags, err := c.Repos.Tags.GetAll(c, c.GID)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, ref := range refs {
		t, err := unique(tags, ref, tagIdentity)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(ids, t.ID) {
			ids = append(ids, t.ID)
		}
	}
	return ids, nil
}
func (c call) category(ref string, loc bool) (uuid.UUID, error) {
	types, err := c.Repos.EntityTypes.GetAll(c, c.GID)
	if err != nil {
		return uuid.Nil, err
	}
	t, err := unique(types, ref, typeIdentity)
	if err != nil {
		return uuid.Nil, err
	}
	if t.IsLocation != loc {
		return uuid.Nil, problem("Category must match the entity kind")
	}
	return t.ID, nil
}

type tagInput struct {
	Target      string  `json:"target,omitempty"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Color       *string `json:"color,omitempty"`
	Icon        *string `json:"icon,omitempty"`
	Parent      *string `json:"parent,omitempty"`
}

func saveTag(c call, in tagInput) (any, error) {
	tags, err := c.Repos.Tags.GetAll(c, c.GID)
	if err != nil {
		return nil, err
	}
	var t repo.TagSummary
	if in.Target != "" {
		t, err = unique(tags, in.Target, tagIdentity)
		if err != nil {
			return nil, err
		}
	}
	d := repo.TagCreate{ParentID: t.ParentID, Name: strings.TrimSpace(value(in.Name, t.Name)), Description: value(in.Description, t.Description), Color: value(in.Color, t.Color), Icon: value(in.Icon, t.Icon)}
	if in.Parent != nil {
		d.ParentID = uuid.Nil
		if *in.Parent != "" {
			p, err := unique(tags, *in.Parent, tagIdentity)
			if err != nil {
				return nil, err
			}
			d.ParentID = p.ID
		}
	}
	if validate.Check(d) != nil {
		return nil, problem("Provide a tag name (1–255 characters) and description up to 1000 characters")
	}
	if in.Target == "" {
		return c.Repos.Tags.Create(c, c.GID, d)
	}
	return c.Repos.Tags.UpdateByGroup(c, c.GID, repo.TagUpdate{ID: t.ID, Name: d.Name, Description: d.Description, Color: d.Color, Icon: d.Icon, ParentID: d.ParentID})
}

type typeInput struct {
	Target     string  `json:"target,omitempty"`
	Name       string  `json:"name"`
	IsLocation bool    `json:"isLocation,omitempty" jsonschema:"Only used when creating a category"`
	Icon       *string `json:"icon,omitempty"`
}

func saveType(c call, in typeInput) (any, error) {
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 255 {
		return nil, problem("Provide a category name up to 255 bytes")
	}
	if in.Target == "" {
		return c.Repos.EntityTypes.Create(c, c.GID, repo.EntityTypeCreate{Name: in.Name, Icon: value(in.Icon, ""), IsLocation: in.IsLocation})
	}
	types, err := c.Repos.EntityTypes.GetAll(c, c.GID)
	if err != nil {
		return nil, err
	}
	t, err := unique(types, in.Target, typeIdentity)
	if err != nil {
		return nil, err
	}
	return c.Repos.EntityTypes.Update(c, c.GID, repo.EntityTypeUpdate{ID: t.ID, Name: in.Name, Icon: value(in.Icon, t.Icon), IsLocation: t.IsLocation, DefaultTemplateID: t.DefaultTemplateID})
}

type history struct {
	Item   string `json:"item,omitempty"`
	Status string `json:"status,omitempty" jsonschema:"scheduled, completed or both"`
}

func listMaintenance(c call, in history) (any, error) {
	filters := repo.MaintenanceFilters{Status: repo.MaintenanceFilterStatus(in.Status)}
	if in.Item == "" {
		return c.Repos.MaintEntry.GetAllMaintenance(c, c.GID, filters)
	}
	i, err := c.index()
	if err != nil {
		return nil, err
	}
	e, err := i.resolve(in.Item)
	if err != nil {
		return nil, err
	}
	return c.Repos.MaintEntry.GetMaintenanceByItemID(c, c.GID, e.ID, filters)
}

type serviceInput struct {
	Item        string  `json:"item"`
	ID          string  `json:"id,omitempty"`
	Name        string  `json:"name"`
	Description string  `json:"description,omitempty"`
	Cost        float64 `json:"cost,omitempty"`
	Completed   string  `json:"completedDate,omitempty"`
	Scheduled   string  `json:"scheduledDate,omitempty"`
}

func saveMaintenance(c call, in serviceInput) (any, error) {
	i, err := c.index()
	if err != nil {
		return nil, err
	}
	e, err := i.resolve(in.Item)
	if err != nil {
		return nil, err
	}
	d := repo.MaintenanceEntryCreate{Name: strings.TrimSpace(in.Name), Description: in.Description, Cost: in.Cost}
	if d.CompletedDate, err = date(in.Completed); err != nil {
		return nil, err
	}
	if d.ScheduledDate, err = date(in.Scheduled); err != nil {
		return nil, err
	}
	if d.Validate() != nil || d.Name == "" {
		return nil, problem("Specify name and at least one of scheduledDate and completedDate")
	}
	if in.ID == "" {
		return c.Repos.MaintEntry.Create(c, c.GID, e.ID, d)
	}
	entries, err := c.Repos.MaintEntry.GetMaintenanceByItemID(c, c.GID, e.ID, repo.MaintenanceFilters{Status: repo.MaintenanceFilterStatusBoth})
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.ID.String() == in.ID {
			return c.Repos.MaintEntry.Update(c, c.GID, entry.ID, repo.MaintenanceEntryUpdate(d))
		}
	}
	return nil, problem("Use list_maintenance to find the record ID for this item")
}

type deletion struct {
	Kind    string `json:"kind" jsonschema:"item, location, tag, category, maintenance or attachment"`
	ID      string `json:"id"`
	Confirm string `json:"confirm" jsonschema:"Repeat exact ID after user approval"`
}

func deleteRecord(c call, in deletion) (any, error) {
	id, err := uuid.Parse(in.ID)
	if err != nil || in.ID != in.Confirm || id == uuid.Nil {
		return nil, problem("Specify the record UUID and repeat it in confirm after user approval")
	}
	required := map[string]int{"item": inventory, "location": organize, "tag": organize, "category": organize, "maintenance": maintenance, "attachment": files}[in.Kind]
	if required&c.permissions == 0 {
		return nil, problem("Unknown kind or missing write permission")
	}
	switch in.Kind {
	case "maintenance":
		err = c.Repos.MaintEntry.Delete(c, c.GID, id)
	case "attachment":
		err = c.Entities.AttachmentDelete(c, c.GID, id)
	case "tag":
		tags, e := c.Repos.Tags.GetAll(c, c.GID)
		if e != nil {
			return nil, e
		}
		if !slices.ContainsFunc(tags, func(t repo.TagSummary) bool { return t.ID == id }) {
			return nil, problem("Check tag ID with list_categories")
		}
		for _, t := range tags {
			if t.ParentID == id {
				return nil, problem("Move child tags first")
			}
		}
		err = c.Repos.Tags.DeleteByGroup(c, c.GID, id)
	default:
		i, e := c.index()
		if e != nil {
			return nil, e
		}
		if in.Kind == "category" {
			types, lookupErr := c.Repos.EntityTypes.GetAll(c, c.GID)
			if lookupErr != nil {
				return nil, lookupErr
			}
			if !slices.ContainsFunc(types, func(t repo.EntityTypeSummary) bool { return t.ID == id }) {
				return nil, problem("Check category ID with list_categories")
			}
			for _, v := range i {
				if v.EntityType != nil && v.EntityType.ID == id {
					return nil, problem("Reassign entities using this category first")
				}
			}
			err = c.Repos.EntityTypes.Delete(c, c.GID, id)
		} else {
			if i[id] == nil || location(i[id]) != (in.Kind == "location") {
				return nil, problem("Check entity ID and kind")
			}
			for _, v := range i {
				if parent(v) == id || value(v.LocationID, uuid.Nil) == id {
					return nil, problem("Move children and stored items first")
				}
			}
			// HomeBox deletes dependent records with an entity. Never let
			// an item-only grant bypass attachment or maintenance permissions.
			if c.permissions&files == 0 {
				entity, err := c.Repos.Entities.GetOneByGroup(c, c.GID, id)
				if err != nil {
					return nil, err
				}
				if len(entity.Attachments) > 0 {
					return nil, problem("Remove attachments first or use a token with attachment permission")
				}
			}
			if c.permissions&maintenance == 0 {
				entries, err := c.Repos.MaintEntry.GetMaintenanceByItemID(c, c.GID, id, repo.MaintenanceFilters{Status: repo.MaintenanceFilterStatusBoth})
				if err != nil {
					return nil, err
				}
				if len(entries) > 0 {
					return nil, problem("Remove maintenance entries first or use a token with maintenance permission")
				}
			}
			err = c.Repos.Entities.DeleteByGroup(c, c.GID, id)
		}
	}
	return object{"deleted": id}, err
}
