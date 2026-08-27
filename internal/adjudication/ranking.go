package adjudication

import (
	"sort"

	"leo-conjunction-uplink-arbiter/internal/domain"
	"leo-conjunction-uplink-arbiter/internal/validation"
)

type RankedCandidate struct {
	Candidate        domain.ManeuverCandidate
	Forecast         domain.Forecast
	RiskReductionPPB int64
}

func RankFeasible(assessments []validation.CandidateAssessment) ([]RankedCandidate, error) {
	ranked := make([]RankedCandidate, 0, len(assessments))
	for _, assessment := range assessments {
		if len(assessment.Reasons) != 0 {
			continue
		}
		reduction, err := domain.CheckedSub(
			assessment.Forecast.PreManeuverHighPPB,
			assessment.Candidate.PostRiskHighPPB,
		)
		if err != nil {
			return nil, err
		}
		ranked = append(ranked, RankedCandidate{
			Candidate:        assessment.Candidate,
			Forecast:         assessment.Forecast,
			RiskReductionPPB: reduction,
		})
	}
	sort.Slice(ranked, func(i, j int) bool {
		left, right := ranked[i], ranked[j]
		if left.Candidate.PostRiskHighPPB != right.Candidate.PostRiskHighPPB {
			return left.Candidate.PostRiskHighPPB < right.Candidate.PostRiskHighPPB
		}
		if left.RiskReductionPPB != right.RiskReductionPPB {
			return left.RiskReductionPPB > right.RiskReductionPPB
		}
		if left.Candidate.FuelCostMG != right.Candidate.FuelCostMG {
			return left.Candidate.FuelCostMG < right.Candidate.FuelCostMG
		}
		if left.Candidate.ExecuteAtNS != right.Candidate.ExecuteAtNS {
			return left.Candidate.ExecuteAtNS < right.Candidate.ExecuteAtNS
		}
		return left.Candidate.ID < right.Candidate.ID
	})
	return ranked, nil
}
