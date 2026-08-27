package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func (s *Store) WriteCandidate(ctx context.Context, expectedVersion int64, key string, candidate domain.ManeuverCandidate, nowNS int64) (domain.EvidenceWriteResult, error) {
	if candidate.ID == "" || candidate.EventID == "" || candidate.ForecastID == "" ||
		candidate.SatelliteID == "" || candidate.SourceID == "" || candidate.SourceSequence <= 0 {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrBadRequest, "candidate identifiers and positive source sequence are required")
	}
	if candidate.ExecuteAtNS <= 0 || candidate.DeltaVUMS < 0 || candidate.FuelCostMG < 0 ||
		candidate.RequiredAttitude == "" || candidate.Constraints.MinPreparationNS < 0 {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrInvalidScaledValue, "candidate scaled values are invalid")
	}
	if err := domain.ValidateRiskInterval(candidate.PostRiskLowPPB, candidate.PostRiskHighPPB); err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	for _, window := range candidate.Constraints.BlackoutWindows {
		if window.StartNS >= window.EndNS {
			return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrInvalidTimeWindow, "blackout start must precede end")
		}
	}
	canonical := candidate
	canonical.PayloadDigest = ""
	canonical.CreatedAtNS = 0
	canonical.LateForRound = 0
	digest, err := domain.DigestJSON(canonical)
	if err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	constraints, err := json.Marshal(candidate.Constraints)
	if err != nil {
		return domain.EvidenceWriteResult{}, domain.WrapError(domain.ErrBadRequest, "invalid candidate constraints", err)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	defer rollback(tx)
	if replay, err := checkIdempotency(ctx, tx, key, "candidate", digest); err != nil {
		return domain.EvidenceWriteResult{}, err
	} else if replay != nil {
		return replay.result, nil
	}
	event, err := eventForWrite(ctx, tx, candidate.EventID)
	if err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	if !event.IncludesSatellite(candidate.SatelliteID) {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrBadRequest, "candidate satellite is not part of event")
	}
	var forecastEvent string
	if err := tx.QueryRowContext(ctx,
		"SELECT event_id FROM forecast_versions WHERE forecast_id=?", candidate.ForecastID,
	).Scan(&forecastEvent); err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	if forecastEvent != candidate.EventID {
		return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrBadRequest, "candidate forecast belongs to another event")
	}
	var sequence int64
	var priorDigest, priorID string
	seqErr := tx.QueryRowContext(ctx, `
		SELECT source_sequence,payload_digest,candidate_id
		FROM maneuver_candidates WHERE event_id=? AND source_id=?
		ORDER BY source_sequence DESC LIMIT 1`,
		candidate.EventID, candidate.SourceID,
	).Scan(&sequence, &priorDigest, &priorID)
	if seqErr != nil && !errors.Is(seqErr, sql.ErrNoRows) {
		return domain.EvidenceWriteResult{}, mapStoreError(seqErr)
	}
	if seqErr == nil && candidate.SourceSequence <= sequence {
		if candidate.SourceSequence < sequence {
			return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrSourceSequenceStale, "candidate source sequence is stale")
		}
		if priorDigest != digest {
			return domain.EvidenceWriteResult{}, domain.NewError(domain.ErrSourceSequenceCollision, "candidate sequence has different payload")
		}
		result := domain.EvidenceWriteResult{Duplicate: true, ResourceID: priorID, EventVersion: event.Version}
		if err := saveIdempotency(ctx, tx, key, "candidate", digest, result, nowNS); err != nil {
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
		INSERT INTO maneuver_candidates(
			candidate_id,event_id,forecast_id,satellite_id,source_id,source_sequence,
			execute_at_ns,delta_v_um_s,fuel_cost_mg,required_attitude,
			post_risk_low_ppb,post_risk_high_ppb,constraint_payload,payload_digest,
			created_at_ns,late_for_round
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		candidate.ID, candidate.EventID, candidate.ForecastID, candidate.SatelliteID,
		candidate.SourceID, candidate.SourceSequence, candidate.ExecuteAtNS,
		candidate.DeltaVUMS, candidate.FuelCostMG, candidate.RequiredAttitude,
		candidate.PostRiskLowPPB, candidate.PostRiskHighPPB, string(constraints),
		digest, nowNS, late,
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
		Accepted: true, LateForRound: late, ResourceID: candidate.ID, EventVersion: event.Version + 1,
	}
	if err := saveIdempotency(ctx, tx, key, "candidate", digest, result, nowNS); err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	if _, err := appendAudit(ctx, tx, event.ID, event.Version+1, "CANDIDATE_ACCEPTED", nil, nowNS); err != nil {
		return domain.EvidenceWriteResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.EvidenceWriteResult{}, mapStoreError(err)
	}
	return result, nil
}

func (s *Store) Candidate(ctx context.Context, id string) (domain.ManeuverCandidate, error) {
	var item domain.ManeuverCandidate
	var constraints string
	err := s.db.QueryRowContext(ctx, `
		SELECT candidate_id,event_id,forecast_id,satellite_id,source_id,source_sequence,
		       execute_at_ns,delta_v_um_s,fuel_cost_mg,required_attitude,
		       post_risk_low_ppb,post_risk_high_ppb,constraint_payload,payload_digest,
		       created_at_ns,late_for_round
		FROM maneuver_candidates WHERE candidate_id=?`, id).Scan(
		&item.ID, &item.EventID, &item.ForecastID, &item.SatelliteID, &item.SourceID,
		&item.SourceSequence, &item.ExecuteAtNS, &item.DeltaVUMS, &item.FuelCostMG,
		&item.RequiredAttitude, &item.PostRiskLowPPB, &item.PostRiskHighPPB,
		&constraints, &item.PayloadDigest, &item.CreatedAtNS, &item.LateForRound,
	)
	if err != nil {
		return item, mapStoreError(err)
	}
	if err := json.Unmarshal([]byte(constraints), &item.Constraints); err != nil {
		return item, domain.WrapError(domain.ErrRecoveryFailed, "stored candidate constraints are corrupt", err)
	}
	return item, nil
}
