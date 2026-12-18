package mcpserver

import (
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"testing"
)

func TestResolvePhysicalAndParentPaths(t *testing.T) {
	i := index{}
	add := func(name string, parent *repo.EntityOut) *repo.EntityOut {
		e := &repo.EntityOut{EntitySummary: repo.EntitySummary{ID: uuid.New(), Name: name}}
		if parent != nil {
			e.Parent = &parent.EntitySummary
		}
		i[e.ID] = e
		return e
	}
	garage := add("Garage", nil)
	kit := add("Kit", garage)
	cable := add("Cable", kit)
	shelf := add("Shelf", nil)
	cable.LocationID = &shelf.ID
	add("Cable", garage)
	_, err := i.resolve("cable")
	require.ErrorContains(t, err, "Ambiguous")
	require.ErrorContains(t, err, cable.ID.String())
	for _, ref := range []string{"GARAGE /kit/Cable", "Shelf / Cable", cable.ID.String()} {
		found, err := i.resolve(ref)
		require.NoError(t, err)
		require.Equal(t, cable.ID, found.ID)
	}
	_, err = i.resolve("Kit / Cable")
	require.ErrorContains(t, err, "No exact match")
	// A malformed cycle in imported inventory must not hang discovery.
	garage.Parent = &kit.EntitySummary
	require.Len(t, i.chain(kit, false), 2)
}

func TestRejectInvalidArgumentsBeforeDatabaseAccess(t *testing.T) {
	c := call{Server: &Server{MaxBytes: 1}}
	for _, f := range []fileInput{
		{Filename: "../image", Data: "YQ=="},
		{Filename: "empty"},
		{Filename: "too large", Data: "YWI="},
		{Filename: "not an image", Data: "YQ==", Type: "photo"},
		{Filename: "internal type", Data: "YQ==", Type: "thumbnail"},
	} {
		_, err := upload(c, f)
		require.Error(t, err)
	}
	for _, f := range []filters{{Kind: "bad"}, {WarrantyTo: "2026-02-31"}, {WarrantyFrom: "2026-01-02", WarrantyTo: "2026-01-01"}} {
		_, err := search(c, f)
		require.Error(t, err)
	}
	_, err := move(c, batch{Items: make([]string, 51)})
	require.Error(t, err)
	id := uuid.NewString()
	_, err = deleteRecord(c, deletion{Kind: "attachment", ID: id, Confirm: id})
	require.ErrorContains(t, err, "permission")
}
