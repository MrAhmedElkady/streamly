// Package session stores HTTP sessions in the sessions table, inside the
// encrypted database file, so logins survive a restart without Redis.
package session

import (
	"time"

	"streamly/app/facades"
	"streamly/internal/sqlitedb"
)

// DatabaseDriver implements goravel's session.Driver on the sessions table.
type DatabaseDriver struct {
	lifetime time.Duration
}

// NewDatabaseDriver returns a driver whose sessions expire after lifetimeMinutes
// of inactivity.
func NewDatabaseDriver(lifetimeMinutes int) *DatabaseDriver {
	return &DatabaseDriver{lifetime: time.Duration(lifetimeMinutes) * time.Minute}
}

func (d *DatabaseDriver) Open(string, string) error { return nil }
func (d *DatabaseDriver) Close() error              { return nil }

func (d *DatabaseDriver) Read(id string) (string, error) {
	var rows []struct{ Payload string }
	err := facades.Orm().Query().Raw(`SELECT payload FROM sessions WHERE id = ? AND last_activity > ?`,
		id, sqlitedb.Format(time.Now().Add(-d.lifetime))).Scan(&rows)
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0].Payload, nil
}

func (d *DatabaseDriver) Write(id, data string) error {
	_, err := facades.Orm().Query().Exec(`INSERT INTO sessions (id, payload, last_activity) VALUES (?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET payload = excluded.payload, last_activity = excluded.last_activity`,
		id, data, sqlitedb.Now())
	return err
}

func (d *DatabaseDriver) Destroy(id string) error {
	_, err := facades.Orm().Query().Exec(`DELETE FROM sessions WHERE id = ?`, id)
	return err
}

// Gc removes sessions idle for longer than maxLifetime seconds.
func (d *DatabaseDriver) Gc(maxLifetime int) error {
	_, err := facades.Orm().Query().Exec(`DELETE FROM sessions WHERE last_activity < ?`,
		sqlitedb.Format(time.Now().Add(-time.Duration(maxLifetime)*time.Second)))
	return err
}
