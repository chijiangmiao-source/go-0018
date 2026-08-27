package validation

import (
	"sort"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

type Snapshot struct {
	Event      domain.Event
	Frozen     domain.FreezeRound
	Forecasts  []domain.Forecast
	Health     []domain.HealthSnapshot
	Candidates []domain.ManeuverCandidate
}

type CandidateAssessment struct {
	Candidate domain.ManeuverCandidate
	Forecast  domain.Forecast
	Reasons   []domain.ReasonCode
}

type Assessment struct {
	FreshForecasts    map[string]domain.Forecast
	HealthBySatellite map[string]domain.HealthSnapshot
	Candidates        []CandidateAssessment
	GlobalReasons     []domain.ReasonCode
	Unrecoverable     bool
}

func Evaluate(snapshot Snapshot, nowNS int64) Assessment {
	result := Assessment{
		FreshForecasts:    make(map[string]domain.Forecast),
		HealthBySatellite: make(map[string]domain.HealthSnapshot),
		Candidates:        make([]CandidateAssessment, 0, len(snapshot.Candidates)),
	}
	event := snapshot.Event
	if nowNS > event.UplinkEndNS {
		result.GlobalReasons = append(result.GlobalReasons, domain.ReasonWindowClosed)
		result.Unrecoverable = true
	}
	for _, forecast := range snapshot.Forecasts {
		age, err := domain.CheckedSub(event.DecisionDeadlineNS, forecast.EpochNS)
		if err != nil || forecast.EpochNS > event.DecisionDeadlineNS {
			continue
		}
		if age <= event.ForecastMaxAgeNS && forecast.ValidUntilNS >= event.DecisionDeadlineNS {
			result.FreshForecasts[forecast.ID] = forecast
		}
	}
	if len(result.FreshForecasts) == 0 {
		result.GlobalReasons = append(result.GlobalReasons, domain.ReasonNoFreshForecast)
	}
	health, contradiction := selectHealth(event, snapshot.Health)
	result.HealthBySatellite = health
	if contradiction {
		result.GlobalReasons = append(result.GlobalReasons, domain.ReasonHealthContradiction)
		result.Unrecoverable = true
	}
	for _, satellite := range []string{event.PrimarySatelliteID, event.SecondarySatelliteID} {
		item, ok := health[satellite]
		if !ok {
			result.GlobalReasons = append(result.GlobalReasons, domain.ReasonMissingHealth)
			continue
		}
		if !item.ThrusterEnabled {
			result.GlobalReasons = append(result.GlobalReasons, domain.ReasonThrusterDisabled)
			result.Unrecoverable = true
		}
	}
	for _, candidate := range snapshot.Candidates {
		assessment := CandidateAssessment{Candidate: candidate}
		forecast, ok := result.FreshForecasts[candidate.ForecastID]
		if !ok {
			assessment.Reasons = append(assessment.Reasons, domain.ReasonForecastMismatch)
		} else {
			assessment.Forecast = forecast
		}
		health, ok := result.HealthBySatellite[candidate.SatelliteID]
		if !ok {
			assessment.Reasons = append(assessment.Reasons, domain.ReasonMissingHealth)
		} else {
			assessment.Reasons = append(assessment.Reasons,
				ValidateCandidate(event, snapshot.Frozen.FrozenAtNS, health, candidate)...)
		}
		assessment.Reasons = SortReasons(assessment.Reasons)
		result.Candidates = append(result.Candidates, assessment)
	}
	if len(snapshot.Candidates) == 0 {
		result.GlobalReasons = append(result.GlobalReasons, domain.ReasonNoCandidate)
	}
	result.GlobalReasons = SortReasons(result.GlobalReasons)
	sort.Slice(result.Candidates, func(i, j int) bool {
		return result.Candidates[i].Candidate.ID < result.Candidates[j].Candidate.ID
	})
	return result
}

func selectHealth(event domain.Event, snapshots []domain.HealthSnapshot) (map[string]domain.HealthSnapshot, bool) {
	filtered := make([]domain.HealthSnapshot, 0, len(snapshots))
	for _, item := range snapshots {
		if item.ObservedAtNS <= event.DecisionDeadlineNS && event.IncludesSatellite(item.SatelliteID) {
			filtered = append(filtered, item)
		}
	}
	contradiction := false
	for left := 0; left < len(filtered); left++ {
		for right := left + 1; right < len(filtered); right++ {
			a, b := filtered[left], filtered[right]
			if a.SatelliteID == b.SatelliteID && a.ObservedAtNS == b.ObservedAtNS &&
				(a.ThrusterEnabled != b.ThrusterEnabled ||
					a.AttitudeMode != b.AttitudeMode ||
					a.FuelMG != b.FuelMG ||
					a.MaxImpulseUMS != b.MaxImpulseUMS) {
				contradiction = true
			}
		}
	}
	sort.Slice(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		if a.SatelliteID != b.SatelliteID {
			return a.SatelliteID < b.SatelliteID
		}
		if a.ObservedAtNS != b.ObservedAtNS {
			return a.ObservedAtNS > b.ObservedAtNS
		}
		if a.SourceSequence != b.SourceSequence {
			return a.SourceSequence > b.SourceSequence
		}
		if a.SourceID != b.SourceID {
			return a.SourceID < b.SourceID
		}
		return a.ID < b.ID
	})
	selected := make(map[string]domain.HealthSnapshot)
	for _, item := range filtered {
		if _, exists := selected[item.SatelliteID]; !exists {
			selected[item.SatelliteID] = item
		}
	}
	return selected, contradiction
}

func SortReasons(reasons []domain.ReasonCode) []domain.ReasonCode {
	seen := make(map[domain.ReasonCode]bool)
	result := make([]domain.ReasonCode, 0, len(reasons))
	for _, reason := range reasons {
		if !seen[reason] {
			seen[reason] = true
			result = append(result, reason)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		left, right := domain.ReasonPriority(result[i]), domain.ReasonPriority(result[j])
		if left != right {
			return left < right
		}
		return result[i] < result[j]
	})
	return result
}
