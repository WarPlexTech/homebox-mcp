package main

import (
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
)

func TestUpgradeLocationOverride(t *testing.T) {
	const driver = "sqlite3"
	const warranty = 20260513000000
	const location = 20260821000000

	for _, tc := range []struct {
		name    string
		through int64
		invalid bool
	}{
		{"official_0.27.1", warranty - 1, false},
		{"already_has_warranty", warranty, false},
		{"unrelated_gap", 20260511000000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ent.Open(driver, "file:"+t.TempDir()+"/test.db?_fk=1&_time_format=sqlite")
			require.NoError(t, err)
			defer c.Close()
			db := c.Sql()
			fs, err := migrations.Migrations(driver)
			require.NoError(t, err)
			goose.SetBaseFS(fs)
			require.NoError(t, goose.SetDialect(driver))
			require.NoError(t, goose.UpTo(db, driver, tc.through))

			// Replay the actual location migration without manufacturing history rows.
			steps, err := goose.CollectMigrations(driver, location-1, location)
			require.NoError(t, err)
			require.Len(t, steps, 1)
			require.NoError(t, steps[0].Up(db))

			err = runMigrations(c, driver)
			if tc.invalid {
				require.ErrorContains(t, err, "missing migrations")
				var count int
				require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM goose_db_version WHERE version_id=$1", warranty).Scan(&count))
				require.Zero(t, count)
				return
			}
			require.NoError(t, err)
			require.NoError(t, runMigrations(c, driver), "restart must be idempotent")
			for _, version := range []int64{warranty, location, 20261211000000} {
				var count int
				require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM goose_db_version WHERE version_id=$1 AND is_applied", version).Scan(&count))
				require.Equal(t, 1, count)
			}
			_, err = db.Exec("SELECT notify_warranty_expiration, entity_location_entities FROM entities LIMIT 0")
			require.NoError(t, err)
		})
	}
}
