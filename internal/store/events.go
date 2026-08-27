package store

import (
	"context"
	"database/sql"
	"fmt"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func (s *Store) CreateEvent(ctx context.Context, event domain.Event, nowNS int64) (domain.Event, error) {
	if err := event.Validate(); err != nil {
		return domain.Event{}, err
	}
	if event.MaxReevaluations == 0 {
		event.MaxReevaluations = 3
	}
	event.State = domain.StateCollecting
	event.RoundNo = 1
	event.Version = 1
	event.CreatedAtNS = nowNS
	event.UpdatedAtNS = nowNS
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Event{}, mapStoreError(err)
	}
	defer rollback(tx)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO conjunction_events(
			event_id,primary_satellite_id,secondary_satellite_id,collect_from_ns,
			decision_deadline_ns,uplink_end_ns,forecast_max_age_ns,
			authorization_threshold_ppb,state,round_no,reevaluation_count,
			max_reevaluations,next_evaluation_ns,version,created_at_ns,updated_at_ns
		) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		event.ID, event.PrimarySatelliteID, event.SecondarySatelliteID, event.CollectFromNS,
		event.DecisionDeadlineNS, event.UplinkEndNS, event.ForecastMaxAgeNS,
		event.AuthorizationThreshold, event.State, event.RoundNo, 0,
		event.MaxReevaluations, nil, event.Version, nowNS, nowNS,
	)
	if err != nil {
		if containsUnique(err) {
			return domain.Event{}, domain.NewError(domain.ErrEventExists, "event identifier already exists")
		}
		return domain.Event{}, mapStoreError(err)
	}
	if _, err := appendAudit(ctx, tx, event.ID, event.Version, "EVENT_CREATED", nil, nowNS); err != nil {
		return domain.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Event{}, mapStoreError(err)
	}
	return event, nil
}

func containsUnique(err error) bool {
	if err == nil {
		return false
	}
	text := err.Error()
	return contains(text, "UNIQUE") || contains(text, "unique") || contains(text, "PRIMARY KEY")
}

func contains(value, fragment string) bool {
	for index := 0; index+len(fragment) <= len(value); index++ {
		if value[index:index+len(fragment)] == fragment {
			return true
		}
	}
	return false
}

func (s *Store) Event(ctx context.Context, eventID string) (domain.Event, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+eventColumns+" FROM conjunction_events WHERE event_id=?", eventID)
	event, err := eventFromScanner(row)
	return event, mapStoreError(err)
}

func (s *Store) ListEvents(ctx context.Context, state domain.EventState, limit, offset int) ([]domain.Event, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	query := "SELECT " + eventColumns + " FROM conjunction_events"
	args := make([]any, 0, 3)
	if state != "" {
		if !state.Valid() {
			return nil, domain.NewError(domain.ErrBadRequest, "unknown event state")
		}
		query += " WHERE state=?"
		args = append(args, state)
	}
	query += " ORDER BY decision_deadline_ns,event_id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapStoreError(err)
	}
	defer rows.Close()
	events := make([]domain.Event, 0)
	for rows.Next() {
		event, err := eventFromScanner(rows)
		if err != nil {
			return nil, mapStoreError(err)
		}
		events = append(events, event)
	}
	return events, mapStoreError(rows.Err())
}

func (s *Store) DueCollecting(ctx context.Context, nowNS int64, limit int) ([]domain.Event, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, "SELECT "+eventColumns+`
		FROM conjunction_events
		WHERE state=? AND decision_deadline_ns<=?
		ORDER BY decision_deadline_ns,event_id LIMIT ?`,
		domain.StateCollecting, nowNS, limit,
	)
	if err != nil {
		return nil, mapStoreError(err)
	}
	defer rows.Close()
	events := make([]domain.Event, 0)
	for rows.Next() {
		event, scanErr := eventFromScanner(rows)
		if scanErr != nil {
			return nil, mapStoreError(scanErr)
		}
		events = append(events, event)
	}
	return events, mapStoreError(rows.Err())
}

func (s *Store) PendingEvents(ctx context.Context) ([]domain.Event, error) {
	return s.eventsByState(ctx, domain.StatePendingDecision)
}

func (s *Store) eventsByState(ctx context.Context, state domain.EventState) ([]domain.Event, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+eventColumns+
		" FROM conjunction_events WHERE state=? ORDER BY decision_deadline_ns,event_id", state)
	if err != nil {
		return nil, mapStoreError(err)
	}
	defer rows.Close()
	events := make([]domain.Event, 0)
	for rows.Next() {
		event, scanErr := eventFromScanner(rows)
		if scanErr != nil {
			return nil, mapStoreError(scanErr)
		}
		events = append(events, event)
	}
	return events, mapStoreError(rows.Err())
}

func (s *Store) Reopen(ctx context.Context, eventID string, expectedVersion, newDeadlineNS, nowNS int64) (domain.Event, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Event{}, mapStoreError(err)
	}
	defer rollback(tx)
	event, err := eventFromScanner(tx.QueryRowContext(ctx,
		"SELECT "+eventColumns+" FROM conjunction_events WHERE event_id=?", eventID))
	if err != nil {
		return domain.Event{}, mapStoreError(err)
	}
	if event.Version != expectedVersion {
		return domain.Event{}, domain.RetryableError(domain.ErrVersionConflict, "event version changed", nil)
	}
	if err := domain.ValidateTransition(event.State, domain.StateCollecting); err != nil {
		return domain.Event{}, err
	}
	if nowNS > event.UplinkEndNS || newDeadlineNS <= nowNS || newDeadlineNS >= event.UplinkEndNS {
		return domain.Event{}, domain.NewError(domain.ErrInvalidTimeWindow, "new deadline must be after now and before uplink end")
	}
	if event.ReevaluationCount >= event.MaxReevaluations {
		return domain.Event{}, domain.NewError(domain.ErrIllegalTransition, "reevaluation quota is exhausted")
	}
	var newEvidence int
	if err := tx.QueryRowContext(ctx, `
		SELECT
			(SELECT count(*) FROM forecast_versions WHERE event_id=? AND late_for_round=?) +
			(SELECT count(*) FROM health_snapshots WHERE event_id=? AND late_for_round=?) +
			(SELECT count(*) FROM maneuver_candidates WHERE event_id=? AND late_for_round=?)`,
		eventID, event.RoundNo, eventID, event.RoundNo, eventID, event.RoundNo,
	).Scan(&newEvidence); err != nil {
		return domain.Event{}, mapStoreError(err)
	}
	if newEvidence == 0 {
		return domain.Event{}, domain.NewError(domain.ErrIllegalTransition, "higher-sequence evidence is required before reopening")
	}
	result, err := tx.ExecContext(ctx, `
		UPDATE conjunction_events SET state=?,round_no=round_no+1,
		reevaluation_count=reevaluation_count+1,decision_deadline_ns=?,
		next_evaluation_ns=NULL,version=version+1,updated_at_ns=?
		WHERE event_id=? AND version=?`,
		domain.StateCollecting, newDeadlineNS, nowNS, eventID, expectedVersion,
	)
	if err != nil {
		return domain.Event{}, mapStoreError(err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return domain.Event{}, domain.RetryableError(domain.ErrVersionConflict, "event version changed", nil)
	}
	for _, table := range []string{"forecast_versions", "health_snapshots", "maneuver_candidates"} {
		if _, err := tx.ExecContext(ctx,
			"UPDATE "+table+" SET late_for_round=? WHERE event_id=? AND late_for_round=?",
			event.RoundNo+1, eventID, event.RoundNo,
		); err != nil {
			return domain.Event{}, mapStoreError(err)
		}
	}
	event.State = domain.StateCollecting
	event.RoundNo++
	event.ReevaluationCount++
	event.DecisionDeadlineNS = newDeadlineNS
	event.NextEvaluationNS = nil
	event.Version++
	event.UpdatedAtNS = nowNS
	if _, err := appendAudit(ctx, tx, event.ID, event.Version, "EVENT_REOPENED", nil, nowNS); err != nil {
		return domain.Event{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Event{}, mapStoreError(err)
	}
	return event, nil
}

func (s *Store) IsolateRecoveryFailure(ctx context.Context, event domain.Event, cause error, nowNS int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return mapStoreError(err)
	}
	defer rollback(tx)
	reasons := []domain.ReasonCode{domain.ReasonHealthContradiction}
	action := fmt.Sprintf("RECOVERY_ISOLATED:%s", cause)
	if _, err := appendAudit(ctx, tx, event.ID, event.Version, action, reasons, nowNS); err != nil {
		return err
	}
	return mapStoreError(tx.Commit())
}

var _ = sql.ErrNoRows
