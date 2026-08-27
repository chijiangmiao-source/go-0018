package store

import (
	"context"
	"database/sql"
	"strconv"
	"strings"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func encodeReasons(reasons []domain.ReasonCode) string {
	values := make([]string, len(reasons))
	for index, reason := range reasons {
		values[index] = string(reason)
	}
	return strings.Join(values, ",")
}

func decodeReasons(raw string) []domain.ReasonCode {
	if raw == "" {
		return []domain.ReasonCode{}
	}
	values := strings.Split(raw, ",")
	reasons := make([]domain.ReasonCode, len(values))
	for index, value := range values {
		reasons[index] = domain.ReasonCode(value)
	}
	return reasons
}

func appendAudit(ctx context.Context, tx *sql.Tx, eventID string, version int64, action string, reasons []domain.ReasonCode, createdAt int64) (string, error) {
	var previous string
	err := tx.QueryRowContext(ctx,
		"SELECT digest FROM audit_entries WHERE event_id=? ORDER BY sequence DESC LIMIT 1",
		eventID,
	).Scan(&previous)
	if err != nil && err != sql.ErrNoRows {
		return "", mapStoreError(err)
	}
	canonical := eventID + "\n" + strconv.FormatInt(version, 10) + "\n" + action + "\n" +
		encodeReasons(reasons) + "\n" + previous + "\n" + strconv.FormatInt(createdAt, 10)
	digest := domain.DigestBytes([]byte(canonical))
	_, err = tx.ExecContext(ctx, `
		INSERT INTO audit_entries(event_id,event_version,action,reason_codes,previous_digest,digest,created_at_ns)
		VALUES(?,?,?,?,?,?,?)`,
		eventID, version, action, encodeReasons(reasons), previous, digest, createdAt,
	)
	if err != nil {
		return "", mapStoreError(err)
	}
	return digest, nil
}

func (s *Store) Audit(ctx context.Context, eventID string) ([]domain.AuditEntry, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT sequence,event_id,event_version,action,reason_codes,previous_digest,digest,created_at_ns
		FROM audit_entries WHERE event_id=? ORDER BY sequence`, eventID)
	if err != nil {
		return nil, mapStoreError(err)
	}
	defer rows.Close()
	entries := make([]domain.AuditEntry, 0)
	for rows.Next() {
		var entry domain.AuditEntry
		var reasons string
		if err := rows.Scan(&entry.Sequence, &entry.EventID, &entry.EventVersion, &entry.Action,
			&reasons, &entry.PreviousDigest, &entry.Digest, &entry.CreatedAtNS); err != nil {
			return nil, mapStoreError(err)
		}
		entry.ReasonCodes = decodeReasons(reasons)
		entries = append(entries, entry)
	}
	return entries, mapStoreError(rows.Err())
}

func (s *Store) LatestAuditDigest(ctx context.Context, eventID string) (string, error) {
	var digest string
	err := s.db.QueryRowContext(ctx,
		"SELECT digest FROM audit_entries WHERE event_id=? ORDER BY sequence DESC LIMIT 1",
		eventID,
	).Scan(&digest)
	return digest, mapStoreError(err)
}
