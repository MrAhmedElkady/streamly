package migrations

// M20261212000001ServerAgentVersion records which release each remote
// server's agent runs, so the panel can offer to update it.
type M20261212000001ServerAgentVersion struct{}

func (r *M20261212000001ServerAgentVersion) Signature() string {
	return "20261212000001_server_agent_version"
}

func (r *M20261212000001ServerAgentVersion) Up() error {
	return execAll(`ALTER TABLE streaming_servers ADD COLUMN agent_version text NOT NULL DEFAULT ''`)
}

func (r *M20261212000001ServerAgentVersion) Down() error {
	return nil
}
