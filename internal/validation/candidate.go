package validation

import "leo-conjunction-uplink-arbiter/internal/domain"

func ValidateCandidate(event domain.Event, frozenAtNS int64, health domain.HealthSnapshot, candidate domain.ManeuverCandidate) []domain.ReasonCode {
	reasons := make([]domain.ReasonCode, 0, 7)
	if !health.ThrusterEnabled {
		reasons = append(reasons, domain.ReasonThrusterDisabled)
	}
	if health.FuelMG < candidate.FuelCostMG {
		reasons = append(reasons, domain.ReasonFuelInsufficient)
	}
	if health.MaxImpulseUMS < candidate.DeltaVUMS {
		reasons = append(reasons, domain.ReasonImpulseExceeded)
	}
	if health.AttitudeMode != candidate.RequiredAttitude {
		reasons = append(reasons, domain.ReasonAttitudeMismatch)
	}
	if candidate.ExecuteAtNS > event.UplinkEndNS {
		reasons = append(reasons, domain.ReasonExecutionAfterUplink)
	}
	preparation, err := domain.CheckedSub(candidate.ExecuteAtNS, frozenAtNS)
	if err != nil || preparation < candidate.Constraints.MinPreparationNS {
		reasons = append(reasons, domain.ReasonPreparationTooShort)
	}
	for _, window := range candidate.Constraints.BlackoutWindows {
		if candidate.ExecuteAtNS >= window.StartNS && candidate.ExecuteAtNS <= window.EndNS {
			reasons = append(reasons, domain.ReasonBlackoutWindow)
			break
		}
	}
	return SortReasons(reasons)
}
