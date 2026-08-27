package domain_test

import (
	"math"
	"testing"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func TestProbabilityRoundHalfToEven(t *testing.T) {
	cases := map[string]int64{
		"0.000000000500": 0,
		"0.000000001500": 2,
		"0.000000001499": 1,
		"0.000000001501": 2,
		"0.123456789500": 123456790,
		"1.000000000000": 1000000000,
	}
	for input, want := range cases {
		got, err := domain.ParseProbability(input)
		if err != nil {
			t.Fatalf("%s failed: %v", input, err)
		}
		if got != want {
			t.Fatalf("%s: got %d want %d", input, got, want)
		}
	}
}

func TestProbabilityRejectsInvalidRepresentations(t *testing.T) {
	for _, input := range []string{"NaN", "1e-3", "-0.1", "1.000000000001", "0.1234567890123"} {
		if _, err := domain.ParseProbability(input); !domain.IsCode(err, domain.ErrInvalidScaledValue) {
			t.Fatalf("%s: expected scaled-value error, got %v", input, err)
		}
	}
}

func TestCheckedArithmeticRejectsOverflow(t *testing.T) {
	if _, err := domain.CheckedAdd(math.MaxInt64, 1); !domain.IsCode(err, domain.ErrInvalidScaledValue) {
		t.Fatalf("expected add overflow, got %v", err)
	}
	if _, err := domain.CheckedSub(math.MinInt64, 1); !domain.IsCode(err, domain.ErrInvalidScaledValue) {
		t.Fatalf("expected subtract overflow, got %v", err)
	}
}
