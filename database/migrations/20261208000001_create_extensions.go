package migrations

import "streamly/app/facades"

type M20261208000001CreateExtensions struct{}

func (r *M20261208000001CreateExtensions) Signature() string {
	return "20261208000001_create_extensions"
}

func (r *M20261208000001CreateExtensions) Up() error {
	return execAll(
		`CREATE EXTENSION IF NOT EXISTS citext`,
		`CREATE EXTENSION IF NOT EXISTS pg_trgm`,
	)
}

func (r *M20261208000001CreateExtensions) Down() error {
	return nil // extensions may be shared with other schemas; never drop them
}

// execAll runs raw SQL statements in order. Used where the schema builder
// cannot express the DDL (extensions, CHECKs, partial indexes, citext).
func execAll(statements ...string) error {
	for _, sql := range statements {
		if err := facades.Schema().Sql(sql); err != nil {
			return err
		}
	}
	return nil
}
