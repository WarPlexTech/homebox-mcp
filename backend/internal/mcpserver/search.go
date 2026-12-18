package mcpserver

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type index map[uuid.UUID]*repo.EntityOut

func (c call) index() (index, error) { return c.snapshot(false) }

func (c call) snapshot(details bool) (index, error) {
	rows, err := c.Repos.Entities.InventorySnapshot(c, c.GID, details)
	if err != nil {
		return nil, err
	}
	items := make(index, len(rows))
	for i := range rows {
		items[rows[i].ID] = &rows[i]
	}
	return items, nil
}
func location(e *repo.EntityOut) bool { return e.EntityType != nil && e.EntityType.IsLocation }
func parent(e *repo.EntityOut) uuid.UUID {
	if e.Parent != nil {
		return e.Parent.ID
	}
	return uuid.Nil
}
func (i index) chain(e *repo.EntityOut, physical bool) []uuid.UUID {
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for e != nil && !seen[e.ID] {
		seen[e.ID] = true
		ids = append(ids, e.ID)
		next := parent(e)
		if physical && e.LocationID != nil {
			next = *e.LocationID
		}
		e = i[next]
	}
	slices.Reverse(ids)
	return ids
}
func (i index) path(e *repo.EntityOut, physical bool) string {
	var names []string
	for _, id := range i.chain(e, physical) {
		names = append(names, i[id].Name)
	}
	return strings.Join(names, " / ")
}
func normalize(s string) string {
	parts := strings.Split(s, "/")
	for j, v := range parts {
		parts[j] = strings.ToLower(strings.TrimSpace(v))
	}
	return strings.Join(parts, "/")
}
func (i index) resolve(ref string) (*repo.EntityOut, error) {
	if id, err := uuid.Parse(ref); err == nil && i[id] != nil {
		return i[id], nil
	}
	key := normalize(ref)
	var found *repo.EntityOut
	var choices []string
	for _, e := range i {
		if key != "" && (normalize(e.Name) == key || strings.Contains(key, "/") && (normalize(i.path(e, false)) == key || normalize(i.path(e, true)) == key)) {
			found = e
			choices = append(choices, i.path(e, true)+" ("+e.ID.String()+")")
			if len(choices) == 5 {
				break
			}
		}
	}
	if len(choices) > 1 {
		return nil, problem("Ambiguous name. Ask which one, then use its ID: %s", strings.Join(choices, ", "))
	}
	if found == nil {
		return nil, problem("No exact match for %q. Use search_inventory and retry with a returned ID.", ref)
	}
	return found, nil
}

type target struct {
	Target string `json:"target"`
}

func get(c call, in target) (any, error) {
	i, err := c.index()
	if err != nil {
		return nil, err
	}
	e, err := i.resolve(in.Target)
	if err != nil {
		return nil, err
	}
	out, err := c.Repos.Entities.GetOneByGroup(c, c.GID, e.ID)
	if err != nil {
		return nil, err
	}
	for j := range out.Attachments {
		out.Attachments[j].Path = ""
		out.Attachments[j].Thumbnail = nil
	}
	children := []object{}
	for _, child := range i {
		if parent(child) == e.ID {
			children = append(children, object{"id": child.ID, "name": child.Name, "path": i.path(child, true)})
		}
	}
	return object{"entity": out, "children": children, "physicalPath": i.path(e, true), "parentPath": i.path(e, false)}, nil
}

type filters struct {
	Query           string `json:"query,omitempty" jsonschema:"Substring of name, description, asset ID, manufacturer, serial, model, notes or custom fields"`
	Kind            string `json:"kind,omitempty" jsonschema:"item or location. Omit for both"`
	Within          string `json:"within,omitempty" jsonschema:"Location or container, including descendants"`
	Tag             string `json:"tag,omitempty"`
	Category        string `json:"category,omitempty"`
	WarrantyFrom    string `json:"warrantyFrom,omitempty"`
	WarrantyTo      string `json:"warrantyTo,omitempty"`
	Duplicates      bool   `json:"duplicates,omitempty" jsonschema:"Same normalized name or nonempty serial number"`
	IncludeArchived bool   `json:"includeArchived,omitempty"`
	Page            int    `json:"page,omitempty" jsonschema:"One based, 50 per page"`
}

func search(c call, f filters) (any, error) {
	if f.Kind != "" && f.Kind != "item" && f.Kind != "location" {
		return nil, problem("kind must be item or location")
	}
	for _, d := range []string{f.WarrantyFrom, f.WarrantyTo} {
		if _, err := time.Parse(time.DateOnly, d); d != "" && err != nil {
			return nil, problem("Use YYYY-MM-DD for warranty bounds")
		}
	}
	if f.WarrantyTo != "" && f.WarrantyFrom > f.WarrantyTo {
		return nil, problem("warrantyFrom must be on or before warrantyTo")
	}
	i, err := c.snapshot(true)
	if err != nil {
		return nil, err
	}
	var root *repo.EntityOut
	if f.Within != "" {
		root, err = i.resolve(f.Within)
		if err != nil {
			return nil, err
		}
	}
	names, serials := map[string]int{}, map[string]int{}
	for _, e := range i {
		if f.Duplicates && !location(e) && (!e.Archived || f.IncludeArchived) {
			names[normalize(e.Name)]++
			serials[normalize(e.SerialNumber)]++
		}
	}
	var matches []*repo.EntityOut
	var units, value float64
	count := 0
	for _, e := range i {
		loc := location(e)
		if e.Archived && !f.IncludeArchived || f.Kind == "item" && loc || f.Kind == "location" && !loc {
			continue
		}
		if root != nil && (root.ID == e.ID || !slices.Contains(i.chain(e, location(root)), root.ID)) {
			continue
		}
		if f.Tag != "" && !slices.ContainsFunc(e.Tags, func(t repo.TagSummary) bool { return strings.EqualFold(t.Name, f.Tag) || t.ID.String() == f.Tag }) {
			continue
		}
		if f.Category != "" && (e.EntityType == nil || !strings.EqualFold(e.EntityType.Name, f.Category) && e.EntityType.ID.String() != f.Category) {
			continue
		}
		if f.Query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{e.Name, e.Description, e.AssetID.String(), e.Manufacturer, e.SerialNumber, e.ModelNumber, e.Notes, fmt.Sprint(e.Fields)}, " ")), strings.ToLower(f.Query)) {
			continue
		}
		d := e.WarrantyExpires.String()
		if (f.WarrantyFrom != "" || f.WarrantyTo != "") && (e.LifetimeWarranty || d == "" || d < f.WarrantyFrom || f.WarrantyTo != "" && d > f.WarrantyTo) {
			continue
		}
		if f.Duplicates && (loc || names[normalize(e.Name)] < 2 && (normalize(e.SerialNumber) == "" || serials[normalize(e.SerialNumber)] < 2)) {
			continue
		}
		matches = append(matches, e)
		if !loc {
			units += e.Quantity
			value += e.Quantity * e.PurchasePrice
			count++
		}
	}
	slices.SortFunc(matches, func(a, b *repo.EntityOut) int {
		if a.Name == b.Name {
			return strings.Compare(a.ID.String(), b.ID.String())
		}
		return strings.Compare(a.Name, b.Name)
	})
	if f.Page < 1 {
		f.Page = 1
	}
	if f.Page > max(1, (len(matches)+49)/50) {
		return nil, problem("Page out of range. Start at page 1.")
	}
	start := (f.Page - 1) * 50
	rows := []object{}
	for _, e := range matches[start:min(start+50, len(matches))] {
		rows = append(rows, object{"id": e.ID, "name": e.Name, "path": i.path(e, true), "isLocation": location(e), "quantity": e.Quantity, "purchasePrice": e.PurchasePrice, "warrantyExpires": e.WarrantyExpires, "serialNumber": e.SerialNumber, "assetId": e.AssetID})
	}
	return object{"results": rows, "page": f.Page, "matches": len(matches), "items": count, "units": units, "purchaseValue": value}, nil
}

// statistics reports the same collection totals as the HomeBox dashboard.
func statistics(c call, _ struct{}) (any, error) {
	group, err := c.Repos.Groups.GroupByID(c, c.GID)
	if err != nil {
		return nil, err
	}
	totals, err := c.Repos.Groups.StatsGroup(c, c.GID)
	if err != nil {
		return nil, err
	}
	return object{"collection": group.Name, "currency": group.Currency, "totals": totals}, nil
}
