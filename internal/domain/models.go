package domain

import "time"

type Event struct {
	ID                     string     `json:"event_id"`
	PrimarySatelliteID     string     `json:"primary_satellite_id"`
	SecondarySatelliteID   string     `json:"secondary_satellite_id"`
	CollectFromNS          int64      `json:"collect_from_ns"`
	DecisionDeadlineNS     int64      `json:"decision_deadline_ns"`
	UplinkEndNS            int64      `json:"uplink_end_ns"`
	ForecastMaxAgeNS       int64      `json:"forecast_max_age_ns"`
	AuthorizationThreshold int64      `json:"authorization_threshold_ppb"`
	State                  EventState `json:"state"`
	RoundNo                int        `json:"round_no"`
	ReevaluationCount      int        `json:"reevaluation_count"`
	MaxReevaluations       int        `json:"max_reevaluations"`
	NextEvaluationNS       *int64     `json:"next_evaluation_ns,omitempty"`
	Version                int64      `json:"version"`
	CreatedAtNS            int64      `json:"created_at_ns"`
	UpdatedAtNS            int64      `json:"updated_at_ns"`
}

func (e Event) Validate() error {
	if e.ID == "" || e.PrimarySatelliteID == "" || e.SecondarySatelliteID == "" || e.PrimarySatelliteID == e.SecondarySatelliteID {
		return NewError(ErrBadRequest, "event and two distinct satellite identifiers are required")
	}
	if e.CollectFromNS >= e.DecisionDeadlineNS || e.DecisionDeadlineNS >= e.UplinkEndNS || e.ForecastMaxAgeNS <= 0 {
		return NewError(ErrInvalidTimeWindow, "require collect_from < decision_deadline < uplink_end and positive forecast age")
	}
	if err := ValidateRiskInterval(0, e.AuthorizationThreshold); err != nil {
		return err
	}
	if e.MaxReevaluations < 0 {
		return NewError(ErrBadRequest, "max reevaluations cannot be negative")
	}
	return nil
}

func (e Event) IncludesSatellite(id string) bool {
	return id == e.PrimarySatelliteID || id == e.SecondarySatelliteID
}

func (e Event) Deadline() time.Time {
	return time.Unix(0, e.DecisionDeadlineNS).UTC()
}

func (e Event) UplinkEnd() time.Time {
	return time.Unix(0, e.UplinkEndNS).UTC()
}

type Forecast struct {
	ID                   string `json:"forecast_id"`
	EventID              string `json:"event_id"`
	SourceID             string `json:"source_id"`
	SourceSequence       int64  `json:"source_sequence"`
	EpochNS              int64  `json:"epoch_ns"`
	ValidUntilNS         int64  `json:"valid_until_ns"`
	PreManeuverLowPPB    int64  `json:"pre_maneuver_low_ppb"`
	PreManeuverHighPPB   int64  `json:"pre_maneuver_high_ppb"`
	PayloadDigest        string `json:"payload_digest"`
	AcceptedEventVersion int64  `json:"accepted_event_version"`
	CreatedAtNS          int64  `json:"created_at_ns"`
	LateForRound         int    `json:"late_for_round,omitempty"`
}

type HealthSnapshot struct {
	ID              string `json:"snapshot_id"`
	EventID         string `json:"event_id"`
	SatelliteID     string `json:"satellite_id"`
	SourceID        string `json:"source_id"`
	SourceSequence  int64  `json:"source_sequence"`
	ObservedAtNS    int64  `json:"observed_at_ns"`
	ThrusterEnabled bool   `json:"thruster_enabled"`
	AttitudeMode    string `json:"attitude_mode"`
	FuelMG          int64  `json:"fuel_mg"`
	MaxImpulseUMS   int64  `json:"max_impulse_um_s"`
	PayloadDigest   string `json:"payload_digest"`
	CreatedAtNS     int64  `json:"created_at_ns"`
	LateForRound    int    `json:"late_for_round,omitempty"`
}

type BlackoutWindow struct {
	StartNS int64 `json:"start_ns"`
	EndNS   int64 `json:"end_ns"`
}

type CandidateConstraints struct {
	MinPreparationNS int64            `json:"min_preparation_ns"`
	BlackoutWindows  []BlackoutWindow `json:"blackout_windows"`
}

type ManeuverCandidate struct {
	ID               string               `json:"candidate_id"`
	EventID          string               `json:"event_id"`
	ForecastID       string               `json:"forecast_id"`
	SatelliteID      string               `json:"satellite_id"`
	SourceID         string               `json:"source_id"`
	SourceSequence   int64                `json:"source_sequence"`
	ExecuteAtNS      int64                `json:"execute_at_ns"`
	DeltaVUMS        int64                `json:"delta_v_um_s"`
	FuelCostMG       int64                `json:"fuel_cost_mg"`
	RequiredAttitude string               `json:"required_attitude"`
	PostRiskLowPPB   int64                `json:"post_risk_low_ppb"`
	PostRiskHighPPB  int64                `json:"post_risk_high_ppb"`
	Constraints      CandidateConstraints `json:"constraints"`
	PayloadDigest    string               `json:"payload_digest"`
	CreatedAtNS      int64                `json:"created_at_ns"`
	LateForRound     int                  `json:"late_for_round,omitempty"`
}

type EvidenceKind string

const (
	EvidenceForecast  EvidenceKind = "forecast"
	EvidenceHealth    EvidenceKind = "health"
	EvidenceCandidate EvidenceKind = "candidate"
)

type FrozenEvidence struct {
	EventID        string       `json:"event_id"`
	RoundNo        int          `json:"round_no"`
	Kind           EvidenceKind `json:"evidence_kind"`
	EvidenceID     string       `json:"evidence_id"`
	SourceID       string       `json:"source_id"`
	SourceSequence int64        `json:"source_sequence"`
	ContentDigest  string       `json:"content_digest"`
	StableOrder    int          `json:"stable_order"`
}

type FreezeRound struct {
	EventID            string           `json:"event_id"`
	RoundNo            int              `json:"round_no"`
	FrozenAtNS         int64            `json:"frozen_at_ns"`
	FrozenEventVersion int64            `json:"frozen_event_version"`
	Status             string           `json:"status"`
	Evidence           []FrozenEvidence `json:"evidence"`
}

type Decision struct {
	EventID             string       `json:"event_id"`
	RoundNo             int          `json:"round_no"`
	Outcome             Outcome      `json:"outcome"`
	SelectedCandidateID string       `json:"selected_candidate_id,omitempty"`
	ReasonCodes         []ReasonCode `json:"reason_codes"`
	AlgorithmVersion    string       `json:"algorithm_version"`
	DecidedAtNS         int64        `json:"decided_at_ns"`
	ResultDigest        string       `json:"result_digest"`
}

type AuthorizationPackage struct {
	PackageID           string `json:"package_id"`
	EventID             string `json:"event_id"`
	RoundNo             int    `json:"round_no"`
	CanonicalPayload    string `json:"canonical_payload"`
	PackageDigest       string `json:"package_digest"`
	PreviousAuditDigest string `json:"previous_audit_digest"`
	CreatedAtNS         int64  `json:"created_at_ns"`
}

type AuditEntry struct {
	Sequence       int64        `json:"sequence"`
	EventID        string       `json:"event_id"`
	EventVersion   int64        `json:"event_version"`
	Action         string       `json:"action"`
	ReasonCodes    []ReasonCode `json:"reason_codes"`
	PreviousDigest string       `json:"previous_digest"`
	Digest         string       `json:"digest"`
	CreatedAtNS    int64        `json:"created_at_ns"`
}

type EvidenceWriteResult struct {
	Accepted     bool   `json:"accepted"`
	Duplicate    bool   `json:"duplicate"`
	LateForRound int    `json:"late_for_round,omitempty"`
	ResourceID   string `json:"resource_id"`
	EventVersion int64  `json:"event_version"`
}
