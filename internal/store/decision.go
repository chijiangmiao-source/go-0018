package store

import (
	"context"
	"database/sql"
	"errors"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func (s *Store) Decision(ctx context.Context, eventID string, round int) (domain.Decision, error) {
	return decisionScanner(s.db.QueryRowContext(ctx, `
		SELECT event_id,round_no,outcome,selected_candidate_id,ordered_reason_codes,
		       algorithm_version,decided_at_ns,result_digest
		FROM adjudication_results WHERE event_id=? AND round_no=?`, eventID, round))
}

func decisionScanner(row interface{ Scan(...any) error }) (domain.Decision, error) {
	var decision domain.Decision
	var reasons string
	err := row.Scan(&decision.EventID, &decision.RoundNo, &decision.Outcome,
		&decision.SelectedCandidateID, &reasons, &decision.AlgorithmVersion,
		&decision.DecidedAtNS, &decision.ResultDigest)
	decision.ReasonCodes = decodeReasons(reasons)
	return decision, mapStoreError(err)
}

func (s *Store) Authorization(ctx context.Context, eventID string) (domain.AuthorizationPackage, error) {
	var item domain.AuthorizationPackage
	err := s.db.QueryRowContext(ctx, `
		SELECT package_id,event_id,round_no,canonical_payload,package_digest,
		       previous_audit_digest,created_at_ns
		FROM authorization_packages WHERE event_id=?`, eventID).Scan(
		&item.PackageID, &item.EventID, &item.RoundNo, &item.CanonicalPayload,
		&item.PackageDigest, &item.PreviousAuditDigest, &item.CreatedAtNS,
	)
	if err != nil {
		return item, mapStoreError(err)
	}
	if domain.DigestBytes([]byte(item.CanonicalPayload)) != item.PackageDigest {
		return item, domain.NewError(domain.ErrAuthorizationDigestMismatch, "stored authorization digest verification failed")
	}
	return item, nil
}

func (s *Store) CommitDecision(ctx context.Context, frozen domain.FreezeRound, decision domain.Decision, authorization *domain.AuthorizationPackage, nextEvaluation *int64) (domain.Decision, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Decision{}, mapStoreError(err)
	}
	defer rollback(tx)
	existing, err := decisionScanner(tx.QueryRowContext(ctx, `
		SELECT event_id,round_no,outcome,selected_candidate_id,ordered_reason_codes,
		       algorithm_version,decided_at_ns,result_digest
		FROM adjudication_results WHERE event_id=? AND round_no=?`,
		frozen.EventID, frozen.RoundNo,
	))
	if err == nil {
		if existing.ResultDigest != decision.ResultDigest {
			return domain.Decision{}, domain.NewError(domain.ErrFrozenSnapshotConflict, "round already has a different decision")
		}
		if authorization != nil {
			var digest string
			if scanErr := tx.QueryRowContext(ctx,
				"SELECT package_digest FROM authorization_packages WHERE event_id=?",
				frozen.EventID).Scan(&digest); scanErr != nil {
				return domain.Decision{}, mapStoreError(scanErr)
			}
			if digest != authorization.PackageDigest {
				return domain.Decision{}, domain.NewError(domain.ErrAuthorizationDigestMismatch, "existing authorization differs")
			}
		}
		if err := tx.Commit(); err != nil {
			return domain.Decision{}, mapStoreError(err)
		}
		return existing, nil
	}
	if !domain.IsCode(err, domain.ErrNotFound) {
		return domain.Decision{}, err
	}
	event, err := eventForWrite(ctx, tx, frozen.EventID)
	if err != nil {
		return domain.Decision{}, err
	}
	if event.State != domain.StatePendingDecision || event.RoundNo != frozen.RoundNo {
		return domain.Decision{}, domain.NewError(domain.ErrIllegalTransition, "event is not awaiting this round's decision")
	}
	var storedVersion int64
	if err := tx.QueryRowContext(ctx, `
		SELECT frozen_event_version FROM freeze_rounds
		WHERE event_id=? AND round_no=?`, frozen.EventID, frozen.RoundNo).Scan(&storedVersion); err != nil {
		return domain.Decision{}, mapStoreError(err)
	}
	if storedVersion != frozen.FrozenEventVersion {
		return domain.Decision{}, domain.NewError(domain.ErrFrozenSnapshotConflict, "frozen event version changed")
	}
	target := domain.EventState(decision.Outcome)
	if err := domain.ValidateTransition(event.State, target); err != nil {
		return domain.Decision{}, err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO adjudication_results(
			event_id,round_no,outcome,selected_candidate_id,ordered_reason_codes,
			algorithm_version,decided_at_ns,result_digest
		) VALUES(?,?,?,?,?,?,?,?)`,
		decision.EventID, decision.RoundNo, decision.Outcome, decision.SelectedCandidateID,
		encodeReasons(decision.ReasonCodes), decision.AlgorithmVersion,
		decision.DecidedAtNS, decision.ResultDigest,
	)
	if err != nil {
		return domain.Decision{}, mapStoreError(err)
	}
	if authorization != nil {
		if decision.Outcome != domain.OutcomeAuthorized {
			return domain.Decision{}, domain.NewError(domain.ErrBadRequest, "only an authorized decision may have a package")
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO authorization_packages(
				package_id,event_id,round_no,canonical_payload,package_digest,
				previous_audit_digest,created_at_ns
			) VALUES(?,?,?,?,?,?,?)`,
			authorization.PackageID, authorization.EventID, authorization.RoundNo,
			authorization.CanonicalPayload, authorization.PackageDigest,
			authorization.PreviousAuditDigest, authorization.CreatedAtNS,
		)
		if err != nil {
			if containsUnique(err) {
				var digest string
				scanErr := tx.QueryRowContext(ctx,
					"SELECT package_digest FROM authorization_packages WHERE event_id=?",
					event.ID).Scan(&digest)
				if scanErr != nil {
					return domain.Decision{}, mapStoreError(scanErr)
				}
				if digest != authorization.PackageDigest {
					return domain.Decision{}, domain.NewError(domain.ErrAuthorizationDigestMismatch, "existing authorization differs")
				}
			} else {
				return domain.Decision{}, mapStoreError(err)
			}
		}
	}
	update, err := tx.ExecContext(ctx, `
		UPDATE conjunction_events SET state=?,next_evaluation_ns=?,version=version+1,updated_at_ns=?
		WHERE event_id=? AND state=?`,
		target, nextEvaluation, decision.DecidedAtNS, event.ID, domain.StatePendingDecision,
	)
	if err != nil {
		return domain.Decision{}, mapStoreError(err)
	}
	affected, _ := update.RowsAffected()
	if affected != 1 {
		return domain.Decision{}, domain.RetryableError(domain.ErrVersionConflict, "event decision state changed", nil)
	}
	if _, err := appendAudit(ctx, tx, event.ID, event.Version+1, "DECISION_"+string(decision.Outcome), decision.ReasonCodes, decision.DecidedAtNS); err != nil {
		return domain.Decision{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Decision{}, mapStoreError(err)
	}
	return decision, nil
}

func (s *Store) AuthorizationCount(ctx context.Context, eventID string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		"SELECT count(*) FROM authorization_packages WHERE event_id=?", eventID).Scan(&count)
	return count, mapStoreError(err)
}

var _ = errors.Is
var _ = sql.ErrNoRows
