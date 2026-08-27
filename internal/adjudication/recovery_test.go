package adjudication_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"leo-conjunction-uplink-arbiter/internal/adjudication"
	"leo-conjunction-uplink-arbiter/internal/domain"
	"leo-conjunction-uplink-arbiter/internal/store"
)

const recoveryEpoch int64 = 1_800_000_000_000_000_000

func seedAuthorizedEvent(t *testing.T, storage *store.Store, clock *domain.FixedClock) domain.AuthorizationPackage {
	t.Helper()
	ctx := context.Background()
	event, err := storage.CreateEvent(ctx, domain.Event{
		ID:                     "RECOVERY",
		PrimarySatelliteID:     "SAT-A",
		SecondarySatelliteID:   "SAT-B",
		CollectFromNS:          recoveryEpoch - 1_000,
		DecisionDeadlineNS:     recoveryEpoch,
		UplinkEndNS:            recoveryEpoch + 10_000,
		ForecastMaxAgeNS:       2_000,
		AuthorizationThreshold: 50,
		MaxReevaluations:       2,
	}, recoveryEpoch-100)
	if err != nil {
		t.Fatal(err)
	}
	forecastResult, err := storage.WriteForecast(ctx, event.Version, "rf", domain.Forecast{
		ID: "F", EventID: event.ID, SourceID: "RADAR", SourceSequence: 1,
		EpochNS: recoveryEpoch, ValidUntilNS: recoveryEpoch + 1_000,
		PreManeuverLowPPB: 100, PreManeuverHighPPB: 500,
	}, recoveryEpoch-90)
	if err != nil {
		t.Fatal(err)
	}
	version := forecastResult.EventVersion
	for index, satellite := range []string{"SAT-A", "SAT-B"} {
		result, err := storage.WriteHealth(ctx, version, "rh-"+satellite, domain.HealthSnapshot{
			ID: "H-" + satellite, EventID: event.ID, SatelliteID: satellite,
			SourceID: "HEALTH", SourceSequence: 1, ObservedAtNS: recoveryEpoch,
			ThrusterEnabled: true, AttitudeMode: "BURN", FuelMG: 100, MaxImpulseUMS: 100,
		}, recoveryEpoch-80+int64(index))
		if err != nil {
			t.Fatal(err)
		}
		version = result.EventVersion
	}
	_, err = storage.WriteCandidate(ctx, version, "rc", domain.ManeuverCandidate{
		ID: "C", EventID: event.ID, ForecastID: "F", SatelliteID: "SAT-A",
		SourceID: "PLANNER", SourceSequence: 1, ExecuteAtNS: recoveryEpoch + 100,
		DeltaVUMS: 10, FuelCostMG: 10, RequiredAttitude: "BURN",
		PostRiskLowPPB: 10, PostRiskHighPPB: 40,
		Constraints: domain.CandidateConstraints{MinPreparationNS: 50},
	}, recoveryEpoch-70)
	if err != nil {
		t.Fatal(err)
	}
	engine := adjudication.New(storage, clock)
	if _, err := engine.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	decision, err := engine.Adjudicate(ctx, event.ID)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Outcome != domain.OutcomeAuthorized || decision.SelectedCandidateID != "C" {
		t.Fatalf("unexpected decision: %#v", decision)
	}
	authorization, err := storage.Authorization(ctx, event.ID)
	if err != nil {
		t.Fatal(err)
	}
	return authorization
}

func TestRestartRecoveryDoesNotDuplicateAuthorization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.db")
	clock := domain.NewFixedClock(time.Unix(0, recoveryEpoch))
	firstStore, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	first := seedAuthorizedEvent(t, firstStore, clock)
	if err := firstStore.Close(); err != nil {
		t.Fatal(err)
	}
	secondStore, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer secondStore.Close()
	engine := adjudication.New(secondStore, clock)
	report, err := engine.Recover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Isolated) != 0 {
		t.Fatalf("recovery isolated event: %#v", report.Isolated)
	}
	decision, err := engine.Adjudicate(context.Background(), "RECOVERY")
	if err != nil || decision.Outcome != domain.OutcomeAuthorized {
		t.Fatalf("recovered adjudication: %#v %v", decision, err)
	}
	second, err := secondStore.Authorization(context.Background(), "RECOVERY")
	if err != nil {
		t.Fatal(err)
	}
	count, err := secondStore.AuthorizationCount(context.Background(), "RECOVERY")
	if err != nil || count != 1 || second.PackageDigest != first.PackageDigest {
		t.Fatalf("count=%d digest=%s/%s err=%v", count, first.PackageDigest, second.PackageDigest, err)
	}
}
