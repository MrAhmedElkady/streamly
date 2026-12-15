package migrations

// M20261215000001ServerDescription lets the owner note what each server is
// for (which channels or customers it carries).
type M20261215000001ServerDescription struct{}

func (r *M20261215000001ServerDescription) Signature() string {
	return "20261215000001_server_description"
}

func (r *M20261215000001ServerDescription) Up() error {
	return execAll(`ALTER TABLE streaming_servers ADD COLUMN description text NOT NULL DEFAULT ''`)
}

func (r *M20261215000001ServerDescription) Down() error {
	return nil
}
