package mcpserver

import (
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

type createInput struct {
	Name         string   `json:"name"`
	Parent       string   `json:"parent,omitempty"`
	Category     string   `json:"category,omitempty"`
	Description  string   `json:"description,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Quantity     *float64 `json:"quantity,omitempty"`
	Manufacturer string   `json:"manufacturer,omitempty"`
	ModelNumber  string   `json:"modelNumber,omitempty"`
}

func createItem(c call, in createInput) (any, error) { return create(c, in, false) }

type locationInput struct {
	Name        string `json:"name"`
	Parent      string `json:"parent,omitempty"`
	Category    string `json:"category,omitempty"`
	Description string `json:"description,omitempty"`
}

func createLocation(c call, in locationInput) (any, error) {
	return create(c, createInput{Name: in.Name, Parent: in.Parent, Category: in.Category, Description: in.Description}, true)
}
func create(c call, in createInput, loc bool) (any, error) {
	d := repo.EntityCreate{Name: strings.TrimSpace(in.Name), Description: in.Description, Quantity: value(in.Quantity, 1), ModelNumber: in.ModelNumber, Manufacturer: in.Manufacturer}
	if in.Parent != "" {
		i, err := c.index()
		if err != nil {
			return nil, err
		}
		p, err := i.resolve(in.Parent)
		if err != nil {
			return nil, err
		}
		if loc && !location(p) {
			return nil, problem("A location requires a location parent")
		}
		d.ParentID = p.ID
	}
	var err error
	if in.Category != "" {
		d.EntityTypeID, err = c.category(in.Category, loc)
		if err != nil {
			return nil, err
		}
	}
	d.TagIDs, err = c.tagIDs(in.Tags)
	if err != nil {
		return nil, err
	}
	if validate.Check(d) != nil || d.Quantity < 0 {
		return nil, problem("Check name (1–255), description (max 1000), quantity and model fields")
	}
	if loc {
		return c.Repos.Entities.CreateContainer(c, c.GID, d)
	}
	return c.Entities.Create(c.Context, d)
}

type customField struct {
	Name    string `json:"name"`
	Type    string `json:"type" jsonschema:"text, number, boolean or time"`
	Text    string `json:"textValue,omitempty"`
	Number  int    `json:"numberValue,omitempty"`
	Boolean bool   `json:"booleanValue,omitempty"`
}
type changes struct {
	Target                   string         `json:"target"`
	Parent                   *string        `json:"parent,omitempty"`
	Location                 *string        `json:"location,omitempty"`
	Category                 *string        `json:"category,omitempty"`
	Tags                     *[]string      `json:"tags,omitempty"`
	Fields                   *[]customField `json:"fields,omitempty"`
	Name                     *string        `json:"name,omitempty"`
	Description              *string        `json:"description,omitempty"`
	Notes                    *string        `json:"notes,omitempty"`
	Manufacturer             *string        `json:"manufacturer,omitempty"`
	ModelNumber              *string        `json:"modelNumber,omitempty"`
	SerialNumber             *string        `json:"serialNumber,omitempty"`
	PurchaseFrom             *string        `json:"purchaseFrom,omitempty"`
	PurchaseDate             *string        `json:"purchaseDate,omitempty"`
	WarrantyExpires          *string        `json:"warrantyExpires,omitempty"`
	WarrantyDetails          *string        `json:"warrantyDetails,omitempty"`
	SoldTo                   *string        `json:"soldTo,omitempty"`
	SoldDate                 *string        `json:"soldDate,omitempty"`
	SoldNotes                *string        `json:"soldNotes,omitempty"`
	AssetID                  *string        `json:"assetId,omitempty"`
	Quantity                 *float64       `json:"quantity,omitempty"`
	PurchasePrice            *float64       `json:"purchasePrice,omitempty"`
	SoldPrice                *float64       `json:"soldPrice,omitempty"`
	Insured                  *bool          `json:"insured,omitempty"`
	Archived                 *bool          `json:"archived,omitempty"`
	LifetimeWarranty         *bool          `json:"lifetimeWarranty,omitempty"`
	NotifyWarrantyExpiration *bool          `json:"notifyWarrantyExpiration,omitempty"`
}

func value[T any](p *T, fallback T) T {
	if p != nil {
		return *p
	}
	return fallback
}
func date(v string) (types.Date, error) {
	if v == "" {
		return types.Date{}, nil
	}
	t, err := time.Parse(time.DateOnly, v)
	if err != nil {
		return types.Date{}, problem("Expected YYYY-MM-DD or empty date")
	}
	return types.DateFromTime(t), nil
}
func (c call) canEdit(e *repo.EntityOut) bool {
	if location(e) {
		return c.permissions&organize != 0
	}
	return c.permissions&inventory != 0
}
func update(c call, in changes) (any, error) {
	i, err := c.index()
	if err != nil {
		return nil, err
	}
	e, err := i.resolve(in.Target)
	if err != nil {
		return nil, err
	}
	if !c.canEdit(e) {
		return nil, problem("Missing write permission for this entity")
	}
	// Merge the patch with a fresh, group-scoped read. The navigation
	// snapshot deliberately excludes metadata, tags and custom fields.
	current, err := c.Repos.Entities.GetOneByGroup(c, c.GID, e.ID)
	if err != nil {
		return nil, err
	}
	e = &current
	if !c.canEdit(e) {
		return nil, problem("Entity kind changed. Check permissions and retry.")
	}
	d := repo.EntityUpdate{ID: e.ID, ParentID: parent(e), LocationID: value(e.LocationID, uuid.Nil), AssetID: e.AssetID, Fields: e.Fields, SyncChildEntityLocations: e.SyncChildEntityLocations,
		Name:                     value(in.Name, e.Name),
		Description:              value(in.Description, e.Description),
		Notes:                    value(in.Notes, e.Notes),
		Manufacturer:             value(in.Manufacturer, e.Manufacturer),
		ModelNumber:              value(in.ModelNumber, e.ModelNumber),
		SerialNumber:             value(in.SerialNumber, e.SerialNumber),
		PurchaseFrom:             value(in.PurchaseFrom, e.PurchaseFrom),
		WarrantyDetails:          value(in.WarrantyDetails, e.WarrantyDetails),
		SoldTo:                   value(in.SoldTo, e.SoldTo),
		SoldNotes:                value(in.SoldNotes, e.SoldNotes),
		Quantity:                 value(in.Quantity, e.Quantity),
		PurchasePrice:            value(in.PurchasePrice, e.PurchasePrice),
		SoldPrice:                value(in.SoldPrice, e.SoldPrice),
		Insured:                  value(in.Insured, e.Insured),
		Archived:                 value(in.Archived, e.Archived),
		LifetimeWarranty:         value(in.LifetimeWarranty, e.LifetimeWarranty),
		NotifyWarrantyExpiration: value(in.NotifyWarrantyExpiration, e.NotifyWarrantyExpiration),
	}
	if in.AssetID != nil {
		a, ok := repo.ParseAssetID(*in.AssetID)
		if !ok || a < 0 {
			return nil, problem("Use a numeric asset ID")
		}
		d.AssetID = a
	}
	if d.PurchaseDate, err = date(value(in.PurchaseDate, e.PurchaseDate.String())); err != nil {
		return nil, err
	}
	if d.SoldDate, err = date(value(in.SoldDate, e.SoldDate.String())); err != nil {
		return nil, err
	}
	if d.WarrantyExpires, err = date(value(in.WarrantyExpires, e.WarrantyExpires.String())); err != nil {
		return nil, err
	}
	if in.Category != nil {
		d.EntityTypeID, err = c.category(*in.Category, location(e))
		if err != nil {
			return nil, err
		}
	}
	if in.Parent != nil {
		d.ParentID = uuid.Nil
		d.LocationID = uuid.Nil
		if *in.Parent != "" {
			p, err := i.resolve(*in.Parent)
			if err != nil {
				return nil, err
			}
			if location(e) && !location(p) || slices.Contains(i.chain(p, false), e.ID) {
				return nil, problem("Invalid parent kind or hierarchy cycle")
			}
			d.ParentID = p.ID
		}
	}
	if in.Location != nil {
		if location(e) {
			return nil, problem("Use parent to move a location")
		}
		d.LocationID = uuid.Nil
		if *in.Location != "" {
			dest, err := i.resolve(*in.Location)
			if err != nil {
				return nil, err
			}
			if !location(dest) {
				return nil, problem("Destination must be a location")
			}
			if p := i[d.ParentID]; p == nil || location(p) {
				if in.Parent != nil && p != nil && p.ID != dest.ID {
					return nil, problem("Specify one destination location, or an item parent and a separate location")
				}
				d.ParentID = dest.ID
			} else {
				d.LocationID = dest.ID
			}
		}
	}
	if in.Tags != nil {
		d.TagIDs, err = c.tagIDs(*in.Tags)
		if err != nil {
			return nil, err
		}
	} else {
		for _, t := range e.Tags {
			d.TagIDs = append(d.TagIDs, t.ID)
		}
	}
	if in.Fields != nil {
		d.Fields = nil
		for _, f := range *in.Fields {
			d.Fields = append(d.Fields, repo.EntityFieldData{Name: f.Name, Type: f.Type, TextValue: f.Text, BooleanValue: f.Boolean, NumberValue: f.Number})
		}
	}
	if strings.TrimSpace(d.Name) == "" || validate.Check(d) != nil || d.Quantity < 0 {
		return nil, problem("Check name, description, quantity and custom field types and lengths")
	}
	_, err = c.Repos.Entities.UpdateByGroup(c, c.GID, d)
	if err != nil {
		return nil, err
	}
	return object{"updated": e.ID, "name": d.Name}, nil
}

type batch struct {
	Items       []string `json:"items"`
	Destination string   `json:"destination"`
}

func move(c call, in batch) (any, error) {
	if len(in.Items) < 1 || len(in.Items) > 50 {
		return nil, problem("Specify 1 to 50 items")
	}
	i, err := c.index()
	if err != nil {
		return nil, err
	}
	dest, err := i.resolve(in.Destination)
	if err != nil {
		return nil, err
	}
	if !location(dest) {
		return nil, problem("Choose a location as destination")
	}
	var patches []repo.EntityPatch
	for _, ref := range in.Items {
		e, err := i.resolve(ref)
		if err != nil {
			return nil, err
		}
		if location(e) {
			return nil, problem("Use update_entity to move locations")
		}
		patch := repo.EntityPatch{ID: e.ID, LocationID: dest.ID}
		if p := i[parent(e)]; p == nil || location(p) {
			patch.ParentID = dest.ID
		}
		patches = append(patches, patch)
	}
	var moved []uuid.UUID
	for _, p := range patches {
		if err := c.Repos.Entities.Patch(c, c.GID, p.ID, p); err != nil {
			return nil, problem("Stopped at %s. Already moved %v. Check remaining items before retrying.", p.ID, moved)
		}
		moved = append(moved, p.ID)
	}
	return object{"moved": moved, "destination": i.path(dest, true)}, nil
}

func duplicate(c call, in target) (any, error) {
	i, err := c.index()
	if err != nil {
		return nil, err
	}
	e, err := i.resolve(in.Target)
	if err != nil {
		return nil, err
	}
	if location(e) {
		return nil, problem("Choose an item to duplicate")
	}
	out, err := c.Entities.Duplicate(c.Context, c.GID, e.ID, repo.DuplicateOptions{CopyCustomFields: true})
	return object{"id": out.ID, "name": out.Name}, err
}

type templateInput struct {
	Template string   `json:"template"`
	Name     string   `json:"name,omitempty"`
	Parent   string   `json:"parent,omitempty"`
	Quantity *float64 `json:"quantity,omitempty"`
}

func fromTemplate(c call, in templateInput) (any, error) {
	templates, err := c.Repos.EntityTemplates.GetAll(c, c.GID)
	if err != nil {
		return nil, err
	}
	summary, err := unique(templates, in.Template, func(t repo.EntityTemplateSummary) (uuid.UUID, string) { return t.ID, t.Name })
	if err != nil {
		return nil, err
	}
	t, err := c.Repos.EntityTemplates.GetOne(c, c.GID, summary.ID)
	if err != nil {
		return nil, err
	}
	d := repo.EntityCreateFromTemplate{Name: strings.TrimSpace(in.Name), Description: t.DefaultDescription, Quantity: value(in.Quantity, t.DefaultQuantity), Manufacturer: t.DefaultManufacturer, ModelNumber: t.DefaultModelNumber, Insured: t.DefaultInsured, LifetimeWarranty: t.DefaultLifetimeWarranty, WarrantyDetails: t.DefaultWarrantyDetails}
	if d.Name == "" {
		d.Name = t.DefaultName
	}
	if d.Name == "" || len(d.Name) > 255 || d.Quantity < 0 {
		return nil, problem("Supply a name up to 255 bytes and nonnegative quantity")
	}
	if t.DefaultLocation != nil {
		d.ParentID = t.DefaultLocation.ID
	}
	if in.Parent != "" {
		i, err := c.index()
		if err != nil {
			return nil, err
		}
		p, err := i.resolve(in.Parent)
		if err != nil {
			return nil, err
		}
		d.ParentID = p.ID
	}
	for _, tag := range t.DefaultTags {
		d.TagIDs = append(d.TagIDs, tag.ID)
	}
	for _, f := range t.Fields {
		d.Fields = append(d.Fields, repo.EntityFieldData{Name: f.Name, Type: f.Type, TextValue: f.TextValue, NumberValue: f.NumberValue, BooleanValue: f.BooleanValue})
	}
	return c.Repos.Entities.CreateFromTemplate(c, c.GID, d)
}
