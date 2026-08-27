package domain_test

import (
	"testing"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func TestNormalStateTransitions(t *testing.T) {
	path := []domain.EventState{
		domain.StateCollecting,
		domain.StatePendingDecision,
		domain.StateAuthorized,
	}
	for index := 0; index < len(path)-1; index++ {
		if err := domain.ValidateTransition(path[index], path[index+1]); err != nil {
			t.Fatalf("transition %s -> %s failed: %v", path[index], path[index+1], err)
		}
	}
}

func TestHoldCanReopenOrTerminate(t *testing.T) {
	for _, target := range []domain.EventState{domain.StateCollecting, domain.StateTerminated} {
		if err := domain.ValidateTransition(domain.StateHold, target); err != nil {
			t.Fatalf("HOLD -> %s failed: %v", target, err)
		}
	}
}

func TestTerminalStatesRejectTransitions(t *testing.T) {
	for _, state := range []domain.EventState{domain.StateAuthorized, domain.StateTerminated} {
		err := domain.ValidateTransition(state, domain.StateCollecting)
		if !domain.IsCode(err, domain.ErrIllegalTransition) {
			t.Fatalf("expected illegal transition from %s, got %v", state, err)
		}
	}
}
