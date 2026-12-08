package migrations

// M20261208000007AllowShutdownEndReason adds 'shutdown': a run stopped because
// Streamly itself stopped. The next boot resumes it instead of counting it as
// a failure.
type M20261208000007AllowShutdownEndReason struct{}

func (r *M20261208000007AllowShutdownEndReason) Signature() string {
	return "20261208000007_allow_shutdown_end_reason"
}

func (r *M20261208000007AllowShutdownEndReason) Up() error {
	return execAll(
		`ALTER TABLE broadcast_runs DROP CONSTRAINT broadcast_runs_end_reason_check`,
		`ALTER TABLE broadcast_runs ADD CONSTRAINT broadcast_runs_end_reason_check
			CHECK (end_reason IN ('user_stop', 'source_eof', 'error', 'schedule_end', 'node_lost', 'superseded', 'shutdown'))`,
	)
}

func (r *M20261208000007AllowShutdownEndReason) Down() error {
	return execAll(
		`UPDATE broadcast_runs SET end_reason = 'node_lost' WHERE end_reason = 'shutdown'`,
		`ALTER TABLE broadcast_runs DROP CONSTRAINT broadcast_runs_end_reason_check`,
		`ALTER TABLE broadcast_runs ADD CONSTRAINT broadcast_runs_end_reason_check
			CHECK (end_reason IN ('user_stop', 'source_eof', 'error', 'schedule_end', 'node_lost', 'superseded'))`,
	)
}
