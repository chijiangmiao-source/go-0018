package store_test

import (
	"context"
	"testing"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func TestFrozenRoundExcludesLateEvidence(t *testing.T) {
	storage := openStore(t)
	event := createStoreEvent(t, storage, "FREEZE-LATE")
	first, err := storage.WriteForecast(context.Background(), event.Version, "before-freeze",
		forecast(event.ID, "forecast-before", "RADAR", 1), storeEpoch)
	if err != nil {
		t.Fatalf("write pre-freeze forecast: %v", err)
	}
	frozen, err := storage.Freeze(context.Background(), event.ID, event.DecisionDeadlineNS)
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if len(frozen.Evidence) != 1 || frozen.Evidence[0].EvidenceID != "forecast-before" {
		t.Fatalf("unexpected frozen evidence: %#v", frozen.Evidence)
	}
	current, err := storage.Event(context.Background(), event.ID)
	if err != nil {
		t.Fatal(err)
	}
	late, err := storage.WriteForecast(context.Background(), current.Version, "after-freeze",
		forecast(event.ID, "forecast-after", "RADAR", 2), event.DecisionDeadlineNS+1)
	if err != nil {
		t.Fatalf("write late forecast: %v", err)
	}
	if late.LateForRound != event.RoundNo || late.EventVersion <= first.EventVersion {
		t.Fatalf("late result not marked correctly: %#v", late)
	}
	again, err := storage.FreezeRound(context.Background(), event.ID, event.RoundNo)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Evidence) != 1 || again.Evidence[0].ContentDigest != frozen.Evidence[0].ContentDigest {
		t.Fatalf("late write polluted frozen round: %#v", again.Evidence)
	}
}

func TestFreezeHonorsExactDeadline(t *testing.T) {
	storage := openStore(t)
	event := createStoreEvent(t, storage, "FREEZE-BOUNDARY")
	if _, err := storage.Freeze(context.Background(), event.ID, event.DecisionDeadlineNS-1); !domain.IsCode(err, domain.ErrTooEarly) {
		t.Fatalf("expected too-early error, got %v", err)
	}
	if _, err := storage.Freeze(context.Background(), event.ID, event.DecisionDeadlineNS); err != nil {
		t.Fatalf("exact deadline should freeze: %v", err)
	}
}

func TestAuthorizationTableIsImmutable(t *testing.T) {
	storage := openStore(t)
	event := createStoreEvent(t, storage, "IMMUTABLE")
	payload := "fixed canonical authorization"
	digest := domain.DigestBytes([]byte(payload))
	_, err := storage.DB().ExecContext(context.Background(),
		"INSERT INTO authorization_packages(package_id,event_id,round_no,canonical_payload,package_digest,previous_audit_digest,created_at_ns) VALUES(?,?,?,?,?,?,?)",
		"auth-fixed", event.ID, 1, payload, digest, "", storeEpoch,
	)
	if err != nil {
		t.Fatalf("insert authorization fixture: %v", err)
	}
	if _, err := storage.DB().ExecContext(context.Background(),
		"UPDATE authorization_packages SET package_digest=? WHERE event_id=?",
		"changed", event.ID); err == nil {
		t.Fatal("authorization UPDATE unexpectedly succeeded")
	}
	if _, err := storage.DB().ExecContext(context.Background(),
		"DELETE FROM authorization_packages WHERE event_id=?", event.ID); err == nil {
		t.Fatal("authorization DELETE unexpectedly succeeded")
	}
	count, err := storage.AuthorizationCount(context.Background(), event.ID)
	if err != nil || count != 1 {
		t.Fatalf("immutable package count=%d err=%v", count, err)
	}
}
