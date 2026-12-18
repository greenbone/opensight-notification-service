// SPDX-FileCopyrightText: 2026 Greenbone AG <https://greenbone.net>
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package repository_test

import (
	"testing"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/greenbone/opensight-notification-service/pkg/repository"
	"github.com/jmoiron/sqlx"
	"github.com/peterldowns/pgtestdb"
	"github.com/stretchr/testify/require"
)

func TestPreserveMailTLSOnUpgrade(t *testing.T) {
	cfg := pgtestdb.Custom(t, pgtestdb.Config{
		DriverName: "postgres", User: "postgres", Password: "password",
		Host: "localhost", Port: "9632", Options: "sslmode=disable",
	}, pgtestdb.NoopMigrator{})
	source, err := iofs.New(repository.MigrationsFS, repository.MigrationDir)
	require.NoError(t, err)
	migrations, err := migrate.NewWithSourceInstance("iofs", source, cfg.URL())
	require.NoError(t, err)
	t.Cleanup(func() {
		sourceErr, dbErr := migrations.Close()
		require.NoError(t, sourceErr)
		require.NoError(t, dbErr)
	})
	require.NoError(t, migrations.Migrate(7))
	db, err := sqlx.Connect("postgres", cfg.URL())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	_, err = db.Exec(`INSERT INTO notification_service.notification_channel
 (channel_type,channel_name,is_tls_enforced) VALUES
 ('mail','starttls',false),('mail','unset',NULL),('mail','implicit',true),('teams','webhook',false)`)
	require.NoError(t, err)
	require.NoError(t, migrations.Migrate(8))

	_, err = db.Exec(`INSERT INTO notification_service.notification_channel
 (channel_type,channel_name,is_tls_enforced) VALUES ('mail','new',false)`)
	require.NoError(t, err)
	require.ErrorIs(t, migrations.Migrate(8), migrate.ErrNoChange)
	var enforced []string
	require.NoError(t, db.Select(&enforced, `SELECT channel_name FROM notification_service.notification_channel
 WHERE is_tls_enforced ORDER BY channel_name`))
	require.Equal(t, []string{"implicit", "starttls", "unset"}, enforced)
	var optional []string
	require.NoError(t, db.Select(&optional, `SELECT channel_name FROM notification_service.notification_channel
 WHERE NOT is_tls_enforced ORDER BY channel_name`))
	require.Equal(t, []string{"new", "webhook"}, optional)
}
