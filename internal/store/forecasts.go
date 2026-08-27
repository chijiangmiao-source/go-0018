package store

import (
	"context"
	"database/sql"
	"errors"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

type idempotencyReplay struct {
	result domain.EvidenceWriteResult
}

func checkIdempotency(ctx context.Context, tx *sql.Tx, key, operation, digest string) (*idempotencyReplay, error) {
	if key == "" {
		return nil, domain.NewError(domain.ErrBadRequest, "Idempotency-Key is required")
	}
	var storedOperation, storedDigest, resourceID string
	var responseCode int
	var eventVersion int64
	var accepted, duplicate, late int
	err := tx.QueryRowContext(ctx, `
		SELECT operation_type,request_digest,response_code,resource_id,event_version,
		       accepted,duplicate,late_for_round
		FROM idempotency_records WHERE idempotency_key=?`, key).Scan(
		&storedOperation, &storedDigest, &responseCode, &resourceID, &eventVersion,
		&accepted, &duplicate, &late,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, mapStoreError(err)
	}
	if storedOperation != operation || storedDigest != digest {
		return nil, domain.NewError(domain.ErrIdempotencyReuse, "idempotency key was used for a different request")
	}
	return &idempotencyReplay{result: domain.EvidenceWriteResult{
		Accepted:     accepted == 1,
		Duplicate:    duplicate == 1,
		LateForRound: late,
		ResourceID:   resourceID,
		EventVersion: eventVersion,
	}}, nil
}

func saveIdempotency(ctx context.Context, tx *sql.Tx, key, operation, digest string, result domain.EvidenceWriteResult, createdAt int64) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO idempotency_records(
			idempotency_key,operation_type,request_digest,response_code,resource_id,
			event_version,accepted,duplicate,late_for_round,created_at_ns
		) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		key, operation, digest, 201, result.ResourceID, result.EventVersion,
		boolInt(result.Accepted), boolInt(result.Duplicate), result.LateForRound, createdAt,
	)
	return mapStoreError(err)
}

func eventForWrite(ctx context.Context, tx *sql.Tx, eventID string) (domain.Event, error) {
	event, err := eventFromScanner(tx.QueryRowContext(ctx,
		"SELECT "+eventColumns+" FROM conjunction_events WHERE event_id=?", eventID))
	return event, mapStoreError(err)
}

func evidenceLateRound(event domain.Event, createdAt int64) int {
	if event.State != domain.StateCollecting || createdAt > event.DecisionDeadlineNS {
		return event.RoundNo
	}
	return 0
}

func (s *Store) WriteForecast(ctx context.Context, expectedVersion int64, key string, forecast domain.Forecast, nowNS int64) (domain.EvidenceWriteResult, error) {
	if forecast.ID == "" || forecast.EventID == "" || forecast.SourceID == "" || forecast.SourceSequence <= 0 {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrBadRequest, "forecast identifiers and positive source sequence are required")
	}
	if forecast.EpochNS <= 0 || forecast.ValidUntilNS < forecast.EpochNS {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrInvalidTimeWindow, "forecast validity is invalid")
	}
	if err := domain.ValidateRiskInterval(forecast.PreManeuverLowPPB, forecast.PreManeuverHighPPB); err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	canonical := forecast
	canonical.PayloadDigest = ""
	canonical.AcceptedEventVersion = 0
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
	if replay, err := checkIdempotency(ctx, tx, key, "forecast", digest); err != nil {
		return domain.EvidenceWriteResult{}, err
	} else if replay != nil {
		return replay.result, nil
	}
	event, err := eventForWrite(ctx, tx, forecast.EventID)
	if err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	var sequence int64
	var priorDigest, priorID string
	seqErr := tx.QueryRowContext(ctx, `
		SELECT source_sequence,payload_digest,forecast_id
		FROM forecast_versions WHERE event_id=? AND source_id=?
		ORDER BY source_sequence DESC LIMIT 1`,
		forecast.EventID, forecast.SourceID,
	).Scan(&sequence, &priorDigest, &priorID)
	if seqErr != nil && !errors.Is(seqErr, sql.ErrNoRows) {
		return domain.EvidenceWriteResult{}, mapStoreError(seqErr)
	}
	if seqErr == nil && forecast.SourceSequence <= sequence {
		if forecast.SourceSequence < sequence {
			return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrSourceSequenceStale, "forecast source sequence is stale")
		}
		if priorDigest != digest {
			return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrSourceSequenceCollision, "forecast sequence has different payload")
		}
		result := domain.EvidenceWriteResult{Duplicate: true, ResourceID: priorID, EventVersion: event.Version}
		if err := saveIdempotency(ctx, tx, key, "forecast", digest, result, nowNS); err != nil {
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
	forecast.PayloadDigest = digest
	forecast.AcceptedEventVersion = event.Version + 1
	forecast.CreatedAtNS = nowNS
	forecast.LateForRound = late
	_, err = tx.ExecContext(ctx, `
		INSERT INTO forecast_versions(
			forecast_id,event_id,source_id,source_sequence,epoch_ns,valid_until_ns,
			pre_maneuver_low_ppb,pre_maneuver_high_ppb,payload_digest,
			accepted_event_version,created_at_ns,late_for_round
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		forecast.ID, forecast.EventID, forecast.SourceID, forecast.SourceSequence,
		forecast.EpochNS, forecast.ValidUntilNS, forecast.PreManeuverLowPPB,
		forecast.PreManeuverHighPPB, digest, event.Version+1, nowNS, late,
	)
	if err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	resultSQL, err := tx.ExecContext(ctx, `
		UPDATE conjunction_events SET version=version+1,updated_at_ns=?
		WHERE event_id=? AND version=?`, nowNS, event.ID, expectedVersion)
	if err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	affected, _ := resultSQL.RowsAffected()
	if affected != 1 {
		return domain.EvidenceWriteResult{}, domain.RetryableError(domain.ErrVersionConflict, "event version changed", nil)
	}
	result := domain.EvidenceWriteResult{
		Accepted: true, LateForRound: late, ResourceID: forecast.ID, EventVersion: event.Version + 1,
	}
	if err := saveIdempotency(ctx, tx, key, "forecast", digest, result, nowNS); err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	if _, err := appendAudit(ctx, tx, event.ID, event.Version+1, "FORECAST_ACCEPTED", nil, nowNS); err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	return result, nil
}

func (s *Store) Forecast(ctx context.Context, id string) (domain.Forecast, error) {
	var item domain.Forecast
	err := s.db.QueryRowContext(ctx, `
		SELECT forecast_id,event_id,source_id,source_sequence,epoch_ns,valid_until_ns,
		       pre_maneuver_low_ppb,pre_maneuver_high_ppb,payload_digest,
		       accepted_event_version,created_at_ns,late_for_round
		FROM forecast_versions WHERE forecast_id=?`, id).Scan(
		&item.ID, &item.EventID, &item.SourceID, &item.SourceSequence, &item.EpochNS,
		&item.ValidUntilNS, &item.PreManeuverLowPPB, &item.PreManeuverHighPPB,
		&item.PayloadDigest, &item.AcceptedEventVersion, &item.CreatedAtNS, &item.LateForRound,
	)
	return item, mapStoreError(err)
}
