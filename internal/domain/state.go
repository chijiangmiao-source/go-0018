package domain

import "fmt"

type EventState string

const (
	StateCollecting      EventState = "COLLECTING"
	StatePendingDecision EventState = "PENDING_DECISION"
	StateAuthorized      EventState = "AUTHORIZED"
	StateHold            EventState = "HOLD"
	StateTerminated      EventState = "TERMINATED"
)

var allowedTransitions = map[EventState]map[EventState]bool{
	StateCollecting:      {StatePendingDecision: true},
	StatePendingDecision: {StateAuthorized: true, StateHold: true, StateTerminated: true},
	StateHold:            {StateCollecting: true, StateTerminated: true},
	StateAuthorized:      {},
	StateTerminated:      {},
}

func ValidateTransition(from, to EventState) error {
	if allowedTransitions[from][to] {
		return nil
	}
	return NewError(ErrIllegalTransition, fmt.Sprintf("transition %s -> %s is not allowed", from, to))
}

func (s EventState) Valid() bool {
	_, ok := allowedTransitions[s]
	return ok
}

func (s EventState) Terminal() bool {
	return s == StateAuthorized || s == StateTerminated
}

type Outcome string

const (
	OutcomeAuthorized Outcome = "AUTHORIZED"
	OutcomeHold       Outcome = "HOLD"
	OutcomeTerminated Outcome = "TERMINATED"
)

type ReasonCode string

const (
	ReasonWindowClosed           ReasonCode = "WINDOW_CLOSED"
	ReasonHealthContradiction    ReasonCode = "HEALTH_CONTRADICTION"
	ReasonThrusterDisabled       ReasonCode = "THRUSTER_DISABLED"
	ReasonMissingHealth          ReasonCode = "MISSING_HEALTH"
	ReasonNoFreshForecast        ReasonCode = "NO_FRESH_FORECAST"
	ReasonNoCandidate            ReasonCode = "NO_CANDIDATE"
	ReasonForecastMismatch       ReasonCode = "FORECAST_MISMATCH"
	ReasonFuelInsufficient       ReasonCode = "FUEL_INSUFFICIENT"
	ReasonImpulseExceeded        ReasonCode = "IMPULSE_EXCEEDED"
	ReasonAttitudeMismatch       ReasonCode = "ATTITUDE_MISMATCH"
	ReasonBlackoutWindow         ReasonCode = "BLACKOUT_WINDOW"
	ReasonPreparationTooShort    ReasonCode = "PREPARATION_TOO_SHORT"
	ReasonExecutionAfterUplink   ReasonCode = "EXECUTION_AFTER_UPLINK"
	ReasonRiskAboveThreshold     ReasonCode = "RISK_ABOVE_THRESHOLD"
	ReasonReevaluationsExhausted ReasonCode = "REEVALUATIONS_EXHAUSTED"
)

var reasonPriority = map[ReasonCode]int{
	ReasonWindowClosed:           10,
	ReasonHealthContradiction:    20,
	ReasonThrusterDisabled:       30,
	ReasonReevaluationsExhausted: 40,
	ReasonMissingHealth:          50,
	ReasonNoFreshForecast:        60,
	ReasonNoCandidate:            70,
	ReasonForecastMismatch:       80,
	ReasonFuelInsufficient:       90,
	ReasonImpulseExceeded:        100,
	ReasonAttitudeMismatch:       110,
	ReasonBlackoutWindow:         120,
	ReasonPreparationTooShort:    130,
	ReasonExecutionAfterUplink:   140,
	ReasonRiskAboveThreshold:     150,
}

func ReasonPriority(code ReasonCode) int {
	if priority, ok := reasonPriority[code]; ok {
		return priority
	}
	return 1000
}
