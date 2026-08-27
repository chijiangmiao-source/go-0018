package store

import (
	"context"
	"database/sql"
	"errors"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func (s *Store) WriteHealth(ctx context.Context, expectedVersion int64, key string, snapshot domain.HealthSnapshot, nowNS int64) (domain.EvidenceWriteResult, error) {
	if snapshot.ID == "" || snapshot.EventID == "" || snapshot.SatelliteID == "" ||
		snapshot.SourceID == "" || snapshot.SourceSequence <= 0 {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrBadRequest, "health identifiers and positive source sequence are required")
	}
	if snapshot.ObservedAtNS <= 0 || snapshot.AttitudeMode == "" || snapshot.FuelMG < 0 || snapshot.MaxImpulseUMS < 0 {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrInvalidScaledValue, "health budgets and observation are invalid")
	}
	canonical := snapshot
	canonical.PayloadDigest = ""
	canonical.CreatedAtNS = 0
	canonical.LateForRound = 0
	digest, err := domain.DigestJSON(canonical)
	if err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	defer rollback(tx)
	if replay, err := checkIdempotency(ctx, tx, key, "health", digest); err != nil {
		return domain.EvidenceWriteResult{}, err
	} else if replay != nil {
		return replay.result, nil
	}
	event, err := eventForWrite(ctx, tx, snapshot.EventID)
	if err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	if !event.IncludesSatellite(snapshot.SatelliteID) {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrBadRequest, "health satellite is not part of event")
	}
	var sequence int64
	var priorDigest, priorID string
	seqErr := tx.QueryRowContext(ctx, `
		SELECT source_sequence,payload_digest,snapshot_id
		FROM health_snapshots WHERE event_id=? AND satellite_id=? AND source_id=?
		ORDER BY source_sequence DESC LIMIT 1`,
		snapshot.EventID, snapshot.SatelliteID, snapshot.SourceID,
	).Scan(&sequence, &priorDigest, &priorID)
	if seqErr != nil && !errors.Is(seqErr, sql.ErrNoRows) {
		return domain.EvidenceWriteResult{}, mapStoreError(seqErr)
	}
	if seqErr == nil && snapshot.SourceSequence <= sequence {
		if snapshot.SourceSequence < sequence {
			return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrSourceSequenceStale, "health source sequence is stale")
		}
		if priorDigest != digest {
			return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrSourceSequenceCollision, "health sequence has different payload")
		}
		result := domain.EvidenceWriteResult{Duplicate: true, ResourceID: priorID, EventVersion: event.Version}
		if err := saveIdempotency(ctx, tx, key, "health", digest, result, nowNS); err != nil {
			return domain.EvidenceWriteResult{}, err
		}
		if err := tx.Commit(); err != nil {
			return domain.EvidenceWriteResult{}, mapStoreError(err)
		}
		return result, nil
	}
	if event.Version != expectedVersion {
		return domain.EvidenceWriteResult{}, domain.RetryableError(domain.ErrVersionConflict, "event version changed", nil)
	}
	late := evidenceLateRound(event, nowNS)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO health_snapshots(
			snapshot_id,event_id,satellite_id,source_id,source_sequence,observed_at_ns,
			thruster_enabled,attitude_mode,fuel_mg,max_impulse_um_s,payload_digest,
			created_at_ns,late_for_round
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		snapshot.ID, snapshot.EventID, snapshot.SatelliteID, snapshot.SourceID,
		snapshot.SourceSequence, snapshot.ObservedAtNS, boolInt(snapshot.ThrusterEnabled),
		snapshot.AttitudeMode, snapshot.FuelMG, snapshot.MaxImpulseUMS, digest, nowNS, late,
	)
	if err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	update, err := tx.ExecContext(ctx, `
		UPDATE conjunction_events SET version=version+1,updated_at_ns=?
		WHERE event_id=? AND version=?`, nowNS, event.ID, expectedVersion)
	if err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	affected, _ := update.RowsAffected()
	if affected != 1 {
		return domain.EvidenceWriteResult{}, domain.RetryableError(domain.ErrVersionConflict, "event version changed", nil)
	}
	result := domain.EvidenceWriteResult{
		Accepted: true, LateForRound: late, ResourceID: snapshot.ID, EventVersion: event.Version + 1,
	}
	if err := saveIdempotency(ctx, tx, key, "health", digest, result, nowNS); err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	if _, err := appendAudit(ctx, tx, event.ID, event.Version+1, "HEALTH_ACCEPTED", nil, nowNS); err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	return result, nil
}

func (s *Store) Health(ctx context.Context, id string) (domain.HealthSnapshot, error) {
	var item domain.HealthSnapshot
	var thruster int
	err := s.db.QueryRowContext(ctx, `
		SELECT snapshot_id,event_id,satellite_id,source_id,source_sequence,observed_at_ns,
		       thruster_enabled,attitude_mode,fuel_mg,max_impulse_um_s,payload_digest,
		       created_at_ns,late_for_round
		FROM health_snapshots WHERE snapshot_id=?`, id).Scan(
		&item.ID, &item.EventID, &item.SatelliteID, &item.SourceID, &item.SourceSequence,
		&item.ObservedAtNS, &thruster, &item.AttitudeMode, &item.FuelMG,
		&item.MaxImpulseUMS, &item.PayloadDigest, &item.CreatedAtNS, &item.LateForRound,
	)
	item.ThrusterEnabled = thruster == 1
	return item, mapStoreError(err)
}
