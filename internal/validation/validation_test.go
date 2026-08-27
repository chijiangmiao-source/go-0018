package validation_test

import (
	"reflect"
	"testing"

	"leo-conjunction-uplink-arbiter/internal/domain"
	"leo-conjunction-uplink-arbiter/internal/validation"
)

const validationDeadline int64 = 2_000_000

func validationEvent() domain.Event {
	return domain.Event{
		ID:                     "VALIDATION",
		PrimarySatelliteID:     "SAT-A",
		SecondarySatelliteID:   "SAT-B",
		CollectFromNS:          1_000_000,
		DecisionDeadlineNS:     validationDeadline,
		UplinkEndNS:            4_000_000,
		ForecastMaxAgeNS:       500_000,
		AuthorizationThreshold: 100,
		State:                  domain.StatePendingDecision,
		RoundNo:                1,
		MaxReevaluations:       2,
	}
}

func healthy(id, satellite string) domain.HealthSnapshot {
	return domain.HealthSnapshot{
		ID:              id,
		EventID:         "VALIDATION",
		SatelliteID:     satellite,
		SourceID:        "HEALTH",
		SourceSequence:  1,
		ObservedAtNS:    validationDeadline,
		ThrusterEnabled: true,
		AttitudeMode:    "BURN",
		FuelMG:          100,
		MaxImpulseUMS:   100,
	}
}

func TestForecastAndUplinkNanosecondBoundaries(t *testing.T) {
	event := validationEvent()
	snapshot := validation.Snapshot{
		Event:  event,
		Frozen: domain.FreezeRound{FrozenAtNS: validationDeadline},
		Forecasts: []domain.Forecast{{
			ID: "F", EventID: event.ID, SourceID: "R", SourceSequence: 1,
			EpochNS:           event.DecisionDeadlineNS - event.ForecastMaxAgeNS,
			ValidUntilNS:      event.DecisionDeadlineNS,
			PreManeuverLowPPB: 10, PreManeuverHighPPB: 200,
		}},
		Health: []domain.HealthSnapshot{healthy("HA", "SAT-A"), healthy("HB", "SAT-B")},
	}
	atEnd := validation.Evaluate(snapshot, event.UplinkEndNS)
	if len(atEnd.FreshForecasts) != 1 || atEnd.Unrecoverable {
		t.Fatalf("closed boundary should remain valid: %#v", atEnd)
	}
	afterEnd := validation.Evaluate(snapshot, event.UplinkEndNS+1)
	if !afterEnd.Unrecoverable || len(afterEnd.GlobalReasons) == 0 ||
		afterEnd.GlobalReasons[0] != domain.ReasonWindowClosed {
		t.Fatalf("one nanosecond after uplink must terminate: %#v", afterEnd)
	}
}

func TestConstraintReasonsHaveFixedOrder(t *testing.T) {
	event := validationEvent()
	health := healthy("H", "SAT-A")
	health.FuelMG = 5
	health.MaxImpulseUMS = 5
	health.AttitudeMode = "SAFE"
	candidate := domain.ManeuverCandidate{
		ID: "C", EventID: event.ID, ForecastID: "F", SatelliteID: "SAT-A",
		ExecuteAtNS: validationDeadline + 5,
		DeltaVUMS:   10, FuelCostMG: 10, RequiredAttitude: "BURN",
		PostRiskLowPPB: 1, PostRiskHighPPB: 2,
		Constraints: domain.CandidateConstraints{
			MinPreparationNS: 10,
			BlackoutWindows:  []domain.BlackoutWindow{{StartNS: validationDeadline, EndNS: validationDeadline + 20}},
		},
	}
	got := validation.ValidateCandidate(event, validationDeadline, health, candidate)
	want := []domain.ReasonCode{
		domain.ReasonFuelInsufficient,
		domain.ReasonImpulseExceeded,
		domain.ReasonAttitudeMismatch,
		domain.ReasonBlackoutWindow,
		domain.ReasonPreparationTooShort,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reasons=%v want=%v", got, want)
	}
}

func TestHealthContradictionIsUnrecoverable(t *testing.T) {
	event := validationEvent()
	left := healthy("HA1", "SAT-A")
	right := healthy("HA2", "SAT-A")
	right.SourceID = "HEALTH-2"
	right.ThrusterEnabled = false
	assessment := validation.Evaluate(validation.Snapshot{
		Event:  event,
		Frozen: domain.FreezeRound{FrozenAtNS: validationDeadline},
		Health: []domain.HealthSnapshot{left, right, healthy("HB", "SAT-B")},
	}, validationDeadline)
	if !assessment.Unrecoverable {
		t.Fatal("contradictory health should be unrecoverable")
	}
	found := false
	for _, reason := range assessment.GlobalReasons {
		found = found || reason == domain.ReasonHealthContradiction
	}
	if !found {
		t.Fatalf("missing contradiction reason: %v", assessment.GlobalReasons)
	}
}
