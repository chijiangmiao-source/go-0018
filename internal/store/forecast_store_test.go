package store_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"leo-conjunction-uplink-arbiter/internal/domain"
	"leo-conjunction-uplink-arbiter/internal/store"
)

const storeEpoch int64 = 1_700_000_000_000_000_000

func openStore(t *testing.T) *store.Store {
	t.Helper()
	storage, err := store.Open(filepath.Join(t.TempDir(), "arbiter.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = storage.Close() })
	return storage
}

func createStoreEvent(t *testing.T, storage *store.Store, id string) domain.Event {
	t.Helper()
	event, err := storage.CreateEvent(context.Background(), domain.Event{
		ID:                     id,
		PrimarySatelliteID:     "SAT-A",
		SecondarySatelliteID:   "SAT-B",
		CollectFromNS:          storeEpoch - 1_000,
		DecisionDeadlineNS:     storeEpoch + 10_000,
		UplinkEndNS:            storeEpoch + 100_000,
		ForecastMaxAgeNS:       50_000,
		AuthorizationThreshold: 100_000,
		MaxReevaluations:       2,
	}, storeEpoch)
	if err != nil {
		t.Fatalf("create event: %v", err)
	}
	return event
}

func forecast(eventID, id, source string, sequence int64) domain.Forecast {
	return domain.Forecast{
		ID:                 id,
		EventID:            eventID,
		SourceID:           source,
		SourceSequence:     sequence,
		EpochNS:            storeEpoch,
		ValidUntilNS:       storeEpoch + 20_000,
		PreManeuverLowPPB:  100_000,
		PreManeuverHighPPB: 200_000,
	}
}

func TestConcurrentForecastVersionConflict(t *testing.T) {
	storage := openStore(t)
	event := createStoreEvent(t, storage, "CONCURRENT")
	start := make(chan struct{})
	errorsSeen := make(chan error, 2)
	var wait sync.WaitGroup
	for index, source := range []string{"RADAR-A", "RADAR-B"} {
		wait.Add(1)
		go func(index int, source string) {
			defer wait.Done()
			<-start
			_, err := storage.WriteForecast(context.Background(), event.Version,
				"concurrent-key-"+source,
				forecast(event.ID, "forecast-"+source, source, 1), storeEpoch+int64(index))
			errorsSeen <- err
		}(index, source)
	}
	close(start)
	wait.Wait()
	close(errorsSeen)
	successes, conflicts := 0, 0
	for err := range errorsSeen {
		switch {
		case err == nil:
			successes++
		case domain.IsCode(err, domain.ErrVersionConflict):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent result: %v", err)
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("got successes=%d conflicts=%d", successes, conflicts)
	}
}

func TestIdempotencyReplayAndReuse(t *testing.T) {
	storage := openStore(t)
	event := createStoreEvent(t, storage, "IDEMPOTENT")
	item := forecast(event.ID, "forecast-1", "RADAR", 1)
	first, err := storage.WriteForecast(context.Background(), event.Version, "global-key", item, storeEpoch)
	if err != nil {
		t.Fatalf("first write: %v", err)
	}
	replayed, err := storage.WriteForecast(context.Background(), event.Version, "global-key", item, storeEpoch+10)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if replayed != first {
		t.Fatalf("replay changed response: %#v != %#v", replayed, first)
	}
	changed := item
	changed.PreManeuverHighPPB++
	_, err = storage.WriteForecast(context.Background(), first.EventVersion, "global-key", changed, storeEpoch+20)
	if !domain.IsCode(err, domain.ErrIdempotencyReuse) {
		t.Fatalf("expected idempotency reuse, got %v", err)
	}
}

func TestSourceSequenceRules(t *testing.T) {
	storage := openStore(t)
	event := createStoreEvent(t, storage, "SEQUENCE")
	item := forecast(event.ID, "forecast-2", "RADAR", 2)
	first, err := storage.WriteForecast(context.Background(), event.Version, "sequence-2", item, storeEpoch)
	if err != nil {
		t.Fatalf("write sequence 2: %v", err)
	}
	stale := forecast(event.ID, "forecast-1", "RADAR", 1)
	if _, err := storage.WriteForecast(context.Background(), first.EventVersion, "sequence-1", stale, storeEpoch+1); !domain.IsCode(err, domain.ErrSourceSequenceStale) {
		t.Fatalf("expected stale sequence, got %v", err)
	}
	duplicate, err := storage.WriteForecast(context.Background(), first.EventVersion, "sequence-2-copy", item, storeEpoch+2)
	if err != nil || !duplicate.Duplicate {
		t.Fatalf("expected duplicate success, got %#v %v", duplicate, err)
	}
	collision := item
	collision.PreManeuverHighPPB++
	if _, err := storage.WriteForecast(context.Background(), first.EventVersion, "sequence-2-collision", collision, storeEpoch+3); !domain.IsCode(err, domain.ErrSourceSequenceCollision) {
		t.Fatalf("expected sequence collision, got %v", err)
	}
}

func TestEventCreationRejectsDuplicateAndTimeOrder(t *testing.T) {
	storage := openStore(t)
	event := createStoreEvent(t, storage, "DUPLICATE")
	if _, err := storage.CreateEvent(context.Background(), event, storeEpoch); !domain.IsCode(err, domain.ErrEventExists) {
		t.Fatalf("expected duplicate event error, got %v", err)
	}
	event.ID = "BAD-TIME"
	event.CollectFromNS = event.DecisionDeadlineNS
	if _, err := storage.CreateEvent(context.Background(), event, storeEpoch); !domain.IsCode(err, domain.ErrInvalidTimeWindow) {
		t.Fatalf("expected invalid time window, got %v", err)
	}
}
