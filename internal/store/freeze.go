package store

import (
	"context"
	"database/sql"
	"errors"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

type FrozenMaterial struct {
	Round      domain.FreezeRound
	Forecasts  []domain.Forecast
	Health     []domain.HealthSnapshot
	Candidates []domain.ManeuverCandidate
}

func (s *Store) Freeze(ctx context.Context, eventID string, nowNS int64) (domain.FreezeRound, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	defer rollback(tx)
	event, err := eventForWrite(ctx, tx, eventID)
	if err != nil {
		return domain.FreezeRound{}, err
	}
	existing, err := freezeRoundTx(ctx, tx, eventID, event.RoundNo)
	if err == nil {
		if commitErr := tx.Commit(); commitErr != nil {
			return domain.FreezeRound{}, mapStoreError(commitErr)
		}
		return existing, nil
	}
	if !domain.IsCode(err, domain.ErrNotFound) {
		return domain.FreezeRound{}, err
	}
	if event.State != domain.StateCollecting {
		return domain.FreezeRound{}, domain.NewError(domain.ErrIllegalTransition, "only a collecting event can be frozen")
	}
	if nowNS < event.DecisionDeadlineNS {
		return domain.FreezeRound{}, domain.NewError(domain.ErrTooEarly, "decision deadline has not been reached")
	}
	if err := domain.ValidateTransition(event.State, domain.StatePendingDecision); err != nil {
		return domain.FreezeRound{}, err
	}
	update, err := tx.ExecContext(ctx, `
		UPDATE conjunction_events SET state=?,version=version+1,updated_at_ns=?
		WHERE event_id=? AND state=? AND version=?`,
		domain.StatePendingDecision, nowNS, event.ID, domain.StateCollecting, event.Version,
	)
	if err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	affected, _ := update.RowsAffected()
	if affected != 1 {
		return domain.FreezeRound{}, domain.RetryableError(domain.ErrVersionConflict, "another freezer won the event", nil)
	}
	frozenVersion := event.Version + 1
	_, err = tx.ExecContext(ctx, `
		INSERT INTO freeze_rounds(event_id,round_no,frozen_at_ns,frozen_event_version,status)
		VALUES(?,?,?,?,?)`,
		event.ID, event.RoundNo, nowNS, frozenVersion, "FROZEN",
	)
	if err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	if err := tx.Commit(); err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	tx, err = s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	defer rollback(tx)
	rows, err := tx.QueryContext(ctx, `
		SELECT evidence_kind,evidence_id,source_id,source_sequence,content_digest
		FROM (
			SELECT 'forecast' AS evidence_kind,forecast_id AS evidence_id,source_id,
			       source_sequence,payload_digest AS content_digest,1 AS kind_order
			FROM forecast_versions
			WHERE event_id=? AND created_at_ns<=? AND late_for_round<>?
			UNION ALL
			SELECT 'health',snapshot_id,source_id,source_sequence,payload_digest,2
			FROM health_snapshots
			WHERE event_id=? AND created_at_ns<=? AND late_for_round<>?
			UNION ALL
			SELECT 'candidate',candidate_id,source_id,source_sequence,payload_digest,3
			FROM maneuver_candidates
			WHERE event_id=? AND created_at_ns<=? AND late_for_round<>?
		)
		ORDER BY kind_order,source_id,source_sequence,evidence_id`,
		event.ID, event.DecisionDeadlineNS, event.RoundNo,
		event.ID, event.DecisionDeadlineNS, event.RoundNo,
		event.ID, event.DecisionDeadlineNS, event.RoundNo,
	)
	if err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	evidence := make([]domain.FrozenEvidence, 0)
	for rows.Next() {
		item := domain.FrozenEvidence{EventID: event.ID, RoundNo: event.RoundNo}
		if err := rows.Scan(&item.Kind, &item.EvidenceID, &item.SourceID,
			&item.SourceSequence, &item.ContentDigest); err != nil {
			rows.Close()
			return domain.FreezeRound{}, mapStoreError(err)
		}
		item.StableOrder = len(evidence)
		evidence = append(evidence, item)
	}
	if err := rows.Close(); err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	for _, item := range evidence {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO frozen_evidence(
				event_id,round_no,evidence_kind,evidence_id,source_id,
				source_sequence,content_digest,stable_order
			) VALUES(?,?,?,?,?,?,?,?)`,
			item.EventID, item.RoundNo, item.Kind, item.EvidenceID, item.SourceID,
			item.SourceSequence, item.ContentDigest, item.StableOrder,
		)
		if err != nil {
			return domain.FreezeRound{}, mapStoreError(err)
		}
	}
	if _, err := appendAudit(ctx, tx, event.ID, frozenVersion, "EVIDENCE_FROZEN", nil, nowNS); err != nil {
		return domain.FreezeRound{}, err
	}
	if err := tx.Commit(); err != nil {
		if containsUnique(err) {
			return s.FreezeRound(ctx, event.ID, event.RoundNo)
		}
		return domain.FreezeRound{}, mapStoreError(err)
	}
	return domain.FreezeRound{
		EventID: event.ID, RoundNo: event.RoundNo, FrozenAtNS: nowNS,
		FrozenEventVersion: frozenVersion, Status: "FROZEN", Evidence: evidence,
	}, nil
}

func freezeRoundTx(ctx context.Context, tx *sql.Tx, eventID string, round int) (domain.FreezeRound, error) {
	var frozen domain.FreezeRound
	err := tx.QueryRowContext(ctx, `
		SELECT event_id,round_no,frozen_at_ns,frozen_event_version,status
		FROM freeze_rounds WHERE event_id=? AND round_no=?`, eventID, round).Scan(
		&frozen.EventID, &frozen.RoundNo, &frozen.FrozenAtNS,
		&frozen.FrozenEventVersion, &frozen.Status,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return frozen, domain.NewError(domain.ErrNotFound, "freeze round not found")
	}
	if err != nil {
		return frozen, mapStoreError(err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT event_id,round_no,evidence_kind,evidence_id,source_id,
		       source_sequence,content_digest,stable_order
		FROM frozen_evidence WHERE event_id=? AND round_no=?
		ORDER BY stable_order`, eventID, round)
	if err != nil {
		return frozen, mapStoreError(err)
	}
	defer rows.Close()
	frozen.Evidence = make([]domain.FrozenEvidence, 0)
	for rows.Next() {
		var item domain.FrozenEvidence
		if err := rows.Scan(&item.EventID, &item.RoundNo, &item.Kind, &item.EvidenceID,
			&item.SourceID, &item.SourceSequence, &item.ContentDigest, &item.StableOrder); err != nil {
			return frozen, mapStoreError(err)
		}
		frozen.Evidence = append(frozen.Evidence, item)
	}
	return frozen, mapStoreError(rows.Err())
}

func (s *Store) FreezeRound(ctx context.Context, eventID string, round int) (domain.FreezeRound, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	defer rollback(tx)
	frozen, err := freezeRoundTx(ctx, tx, eventID, round)
	if err != nil {
		return domain.FreezeRound{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.FreezeRound{}, mapStoreError(err)
	}
	return frozen, nil
}

func (s *Store) LoadFrozenMaterial(ctx context.Context, eventID string, round int) (FrozenMaterial, error) {
	frozen, err := s.FreezeRound(ctx, eventID, round)
	if err != nil {
		return FrozenMaterial{}, err
	}
	material := FrozenMaterial{Round: frozen}
	for _, item := range frozen.Evidence {
		switch item.Kind {
		case domain.EvidenceForecast:
			value, err := s.Forecast(ctx, item.EvidenceID)
			if err != nil {
				return FrozenMaterial{}, err
			}
			if value.PayloadDigest != item.ContentDigest {
				return FrozenMaterial{}, domain.NewError(domain.ErrFrozenSnapshotConflict, "forecast digest changed")
			}
			material.Forecasts = append(material.Forecasts, value)
		case domain.EvidenceHealth:
			value, err := s.Health(ctx, item.EvidenceID)
			if err != nil {
				return FrozenMaterial{}, err
			}
			if value.PayloadDigest != item.ContentDigest {
				return FrozenMaterial{}, domain.NewError(domain.ErrFrozenSnapshotConflict, "health digest changed")
			}
			material.Health = append(material.Health, value)
		case domain.EvidenceCandidate:
			value, err := s.Candidate(ctx, item.EvidenceID)
			if err != nil {
				return FrozenMaterial{}, err
			}
			if value.PayloadDigest != item.ContentDigest {
				return FrozenMaterial{}, domain.NewError(domain.ErrFrozenSnapshotConflict, "candidate digest changed")
			}
			material.Candidates = append(material.Candidates, value)
		default:
			return FrozenMaterial{}, domain.NewError(domain.ErrFrozenSnapshotConflict, "unknown frozen evidence kind")
		}
	}
	return material, nil
}
