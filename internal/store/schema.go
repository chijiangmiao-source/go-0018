package store

import (
	"context"
	"database/sql"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

const schemaVersion = 1

const schemaSQL = `
CREATE TABLE IF NOT EXISTS schema_meta (
	version INTEGER NOT NULL
);
INSERT INTO schema_meta(version)
	SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM schema_meta);

CREATE TABLE IF NOT EXISTS conjunction_events (
	event_id TEXT PRIMARY KEY,
	primary_satellite_id TEXT NOT NULL,
	secondary_satellite_id TEXT NOT NULL,
	collect_from_ns INTEGER NOT NULL,
	decision_deadline_ns INTEGER NOT NULL,
	uplink_end_ns INTEGER NOT NULL,
	forecast_max_age_ns INTEGER NOT NULL,
	authorization_threshold_ppb INTEGER NOT NULL,
	state TEXT NOT NULL,
	round_no INTEGER NOT NULL,
	reevaluation_count INTEGER NOT NULL,
	max_reevaluations INTEGER NOT NULL,
	next_evaluation_ns INTEGER,
	version INTEGER NOT NULL,
	created_at_ns INTEGER NOT NULL,
	updated_at_ns INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS events_deadline_idx
	ON conjunction_events(state, decision_deadline_ns, event_id);

CREATE TABLE IF NOT EXISTS forecast_versions (
	forecast_id TEXT PRIMARY KEY,
	event_id TEXT NOT NULL REFERENCES conjunction_events(event_id),
	source_id TEXT NOT NULL,
	source_sequence INTEGER NOT NULL,
	epoch_ns INTEGER NOT NULL,
	valid_until_ns INTEGER NOT NULL,
	pre_maneuver_low_ppb INTEGER NOT NULL,
	pre_maneuver_high_ppb INTEGER NOT NULL,
	payload_digest TEXT NOT NULL,
	accepted_event_version INTEGER NOT NULL,
	created_at_ns INTEGER NOT NULL,
	late_for_round INTEGER NOT NULL DEFAULT 0,
	UNIQUE(event_id, source_id, source_sequence)
);
CREATE INDEX IF NOT EXISTS forecast_event_idx
	ON forecast_versions(event_id, source_id, source_sequence DESC);

CREATE TABLE IF NOT EXISTS health_snapshots (
	snapshot_id TEXT PRIMARY KEY,
	event_id TEXT NOT NULL REFERENCES conjunction_events(event_id),
	satellite_id TEXT NOT NULL,
	source_id TEXT NOT NULL,
	source_sequence INTEGER NOT NULL,
	observed_at_ns INTEGER NOT NULL,
	thruster_enabled INTEGER NOT NULL,
	attitude_mode TEXT NOT NULL,
	fuel_mg INTEGER NOT NULL,
	max_impulse_um_s INTEGER NOT NULL,
	payload_digest TEXT NOT NULL,
	created_at_ns INTEGER NOT NULL,
	late_for_round INTEGER NOT NULL DEFAULT 0,
	UNIQUE(event_id, satellite_id, source_id, source_sequence)
);
CREATE INDEX IF NOT EXISTS health_event_idx
	ON health_snapshots(event_id, satellite_id, source_id, source_sequence DESC);

CREATE TABLE IF NOT EXISTS maneuver_candidates (
	candidate_id TEXT PRIMARY KEY,
	event_id TEXT NOT NULL REFERENCES conjunction_events(event_id),
	forecast_id TEXT NOT NULL,
	satellite_id TEXT NOT NULL,
	source_id TEXT NOT NULL,
	source_sequence INTEGER NOT NULL,
	execute_at_ns INTEGER NOT NULL,
	delta_v_um_s INTEGER NOT NULL,
	fuel_cost_mg INTEGER NOT NULL,
	required_attitude TEXT NOT NULL,
	post_risk_low_ppb INTEGER NOT NULL,
	post_risk_high_ppb INTEGER NOT NULL,
	constraint_payload TEXT NOT NULL,
	payload_digest TEXT NOT NULL,
	created_at_ns INTEGER NOT NULL,
	late_for_round INTEGER NOT NULL DEFAULT 0,
	UNIQUE(event_id, source_id, source_sequence)
);
CREATE INDEX IF NOT EXISTS candidate_event_idx
	ON maneuver_candidates(event_id, source_id, source_sequence DESC);

CREATE TABLE IF NOT EXISTS freeze_rounds (
	event_id TEXT NOT NULL REFERENCES conjunction_events(event_id),
	round_no INTEGER NOT NULL,
	frozen_at_ns INTEGER NOT NULL,
	frozen_event_version INTEGER NOT NULL,
	status TEXT NOT NULL,
	PRIMARY KEY(event_id, round_no)
);
CREATE TABLE IF NOT EXISTS frozen_evidence (
	event_id TEXT NOT NULL,
	round_no INTEGER NOT NULL,
	evidence_kind TEXT NOT NULL,
	evidence_id TEXT NOT NULL,
	source_id TEXT NOT NULL,
	source_sequence INTEGER NOT NULL,
	content_digest TEXT NOT NULL,
	stable_order INTEGER NOT NULL,
	PRIMARY KEY(event_id, round_no, evidence_kind, evidence_id),
	UNIQUE(event_id, round_no, stable_order),
	FOREIGN KEY(event_id, round_no) REFERENCES freeze_rounds(event_id, round_no)
);

CREATE TABLE IF NOT EXISTS adjudication_results (
	event_id TEXT NOT NULL,
	round_no INTEGER NOT NULL,
	outcome TEXT NOT NULL,
	selected_candidate_id TEXT NOT NULL DEFAULT '',
	ordered_reason_codes TEXT NOT NULL,
	algorithm_version TEXT NOT NULL,
	decided_at_ns INTEGER NOT NULL,
	result_digest TEXT NOT NULL,
	PRIMARY KEY(event_id, round_no),
	FOREIGN KEY(event_id, round_no) REFERENCES freeze_rounds(event_id, round_no)
);

CREATE TABLE IF NOT EXISTS authorization_packages (
	package_id TEXT PRIMARY KEY,
	event_id TEXT NOT NULL UNIQUE REFERENCES conjunction_events(event_id),
	round_no INTEGER NOT NULL,
	canonical_payload TEXT NOT NULL,
	package_digest TEXT NOT NULL,
	previous_audit_digest TEXT NOT NULL,
	created_at_ns INTEGER NOT NULL
);
CREATE TRIGGER IF NOT EXISTS authorization_no_update
	BEFORE UPDATE ON authorization_packages
	BEGIN SELECT RAISE(ABORT, 'authorization packages are immutable'); END;
CREATE TRIGGER IF NOT EXISTS authorization_no_delete
	BEFORE DELETE ON authorization_packages
	BEGIN SELECT RAISE(ABORT, 'authorization packages are immutable'); END;

CREATE TABLE IF NOT EXISTS idempotency_records (
	idempotency_key TEXT PRIMARY KEY,
	operation_type TEXT NOT NULL,
	request_digest TEXT NOT NULL,
	response_code INTEGER NOT NULL,
	resource_id TEXT NOT NULL,
	event_version INTEGER NOT NULL,
	accepted INTEGER NOT NULL,
	duplicate INTEGER NOT NULL,
	late_for_round INTEGER NOT NULL,
	created_at_ns INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS audit_entries (
	sequence INTEGER PRIMARY KEY AUTOINCREMENT,
	event_id TEXT NOT NULL REFERENCES conjunction_events(event_id),
	event_version INTEGER NOT NULL,
	action TEXT NOT NULL,
	reason_codes TEXT NOT NULL,
	previous_digest TEXT NOT NULL,
	digest TEXT NOT NULL,
	created_at_ns INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS audit_event_idx ON audit_entries(event_id, sequence);
`

func (s *Store) migrate(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapStoreError(err)
	}
	defer rollback(tx)
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return mapStoreError(err)
	}
	var version int
	if err := tx.QueryRowContext(ctx, "SELECT version FROM schema_meta LIMIT 1").Scan(&version); err != nil {
		return mapStoreError(err)
	}
	if version != schemaVersion {
		return domain.NewError(domain.ErrSchemaUnsupported, "database schema is newer than this service")
	}
	if err := tx.Commit(); err != nil {
		return mapStoreError(err)
	}
	return nil
}

func eventFromScanner(scanner interface{ Scan(...any) error }) (domain.Event, error) {
	var event domain.Event
	var state string
	var next sql.NullInt64
	err := scanner.Scan(
		&event.ID, &event.PrimarySatelliteID, &event.SecondarySatelliteID,
		&event.CollectFromNS, &event.DecisionDeadlineNS, &event.UplinkEndNS,
		&event.ForecastMaxAgeNS, &event.AuthorizationThreshold, &state,
		&event.RoundNo, &event.ReevaluationCount, &event.MaxReevaluations,
		&next, &event.Version, &event.CreatedAtNS, &event.UpdatedAtNS,
	)
	event.State = domain.EventState(state)
	if next.Valid {
		event.NextEvaluationNS = &next.Int64
	}
	return event, err
}

const eventColumns = `event_id, primary_satellite_id, secondary_satellite_id,
collect_from_ns, decision_deadline_ns, uplink_end_ns, forecast_max_age_ns,
authorization_threshold_ppb, state, round_no, reevaluation_count,
max_reevaluations, next_evaluation_ns, version, created_at_ns, updated_at_ns`
