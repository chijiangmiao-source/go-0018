package domain

import (
	"math"
	"strconv"
	"strings"
)

const ProbabilityScale int64 = 1_000_000_000

func ParseProbability(raw string) (int64, error) {
	if raw == "" || strings.TrimSpace(raw) != raw || strings.ContainsAny(raw, "eE+-") {
		return 0, NewError(ErrInvalidScaledValue, "probability must be an unsigned decimal string")
	}
	parts := strings.Split(raw, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, NewError(ErrInvalidScaledValue, "invalid probability syntax")
	}
	whole, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || whole < 0 || whole > 1 {
		return 0, NewError(ErrInvalidScaledValue, "probability is outside [0,1]")
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
		if fraction == "" || len(fraction) > 12 || !digitsOnly(fraction) {
			return 0, NewError(ErrInvalidScaledValue, "fraction must contain at most 12 digits")
		}
	}
	if whole == 1 && strings.Trim(fraction, "0") != "" {
		return 0, NewError(ErrInvalidScaledValue, "probability is outside [0,1]")
	}
	padded := fraction + strings.Repeat("0", 12-len(fraction))
	base, _ := strconv.ParseInt(padded[:9], 10, 64)
	remainder, _ := strconv.ParseInt(padded[9:], 10, 64)
	if remainder > 500 || (remainder == 500 && base%2 == 1) {
		base++
	}
	result := whole*ProbabilityScale + base
	if result > ProbabilityScale {
		return 0, NewError(ErrInvalidScaledValue, "rounded probability exceeds one")
	}
	return result, nil
}

func digitsOnly(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func ValidateRiskInterval(low, high int64) error {
	if low < 0 || high < 0 || low > ProbabilityScale || high > ProbabilityScale {
		return NewError(ErrInvalidScaledValue, "risk values must be between zero and one billion ppb")
	}
	if low > high {
		return NewError(ErrInvalidRiskInterval, "risk lower bound exceeds upper bound")
	}
	return nil
}

func CheckedSub(left, right int64) (int64, error) {
	if (right > 0 && left < math.MinInt64+right) || (right < 0 && left > math.MaxInt64+right) {
		return 0, NewError(ErrInvalidScaledValue, "scaled subtraction overflow")
	}
	return left - right, nil
}

func CheckedAdd(left, right int64) (int64, error) {
	if (right > 0 && left > math.MaxInt64-right) || (right < 0 && left < math.MinInt64-right) {
		return 0, NewError(ErrInvalidScaledValue, "scaled addition overflow")
	}
	return left + right, nil
}
