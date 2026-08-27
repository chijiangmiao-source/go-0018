package adjudication_test

import (
	"testing"

	"leo-conjunction-uplink-arbiter/internal/adjudication"
	"leo-conjunction-uplink-arbiter/internal/domain"
	"leo-conjunction-uplink-arbiter/internal/validation"
)

func rankedAssessment(id string, postHigh, preHigh, fuel, execute int64) validation.CandidateAssessment {
	return validation.CandidateAssessment{
		Candidate: domain.ManeuverCandidate{
			ID:              id,
			PostRiskHighPPB: postHigh,
			FuelCostMG:      fuel,
			ExecuteAtNS:     execute,
		},
		Forecast: domain.Forecast{PreManeuverHighPPB: preHigh},
	}
}

func TestCandidateRankingUsesEveryTieBreaker(t *testing.T) {
	input := []validation.CandidateAssessment{
		rankedAssessment("id-z", 6, 96, 2, 6),
		rankedAssessment("risk", 5, 20, 9, 9),
		rankedAssessment("id-a", 6, 96, 2, 6),
		rankedAssessment("fuel", 6, 96, 1, 9),
		rankedAssessment("reduction", 6, 106, 9, 9),
		rankedAssessment("execute", 6, 96, 2, 5),
	}
	got, err := adjudication.RankFeasible(input)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"risk", "reduction", "fuel", "execute", "id-a", "id-z"}
	if len(got) != len(want) {
		t.Fatalf("ranked length %d", len(got))
	}
	for index, id := range want {
		if got[index].Candidate.ID != id {
			t.Fatalf("rank[%d]=%s want %s", index, got[index].Candidate.ID, id)
		}
	}
}

func TestInfeasibleCandidatesAreNotRanked(t *testing.T) {
	item := rankedAssessment("blocked", 1, 10, 1, 1)
	item.Reasons = []domain.ReasonCode{domain.ReasonFuelInsufficient}
	ranked, err := adjudication.RankFeasible([]validation.CandidateAssessment{item})
	if err != nil {
		t.Fatal(err)
	}
	if len(ranked) != 0 {
		t.Fatalf("infeasible candidate was ranked: %#v", ranked)
	}
}
