package httpapi

import (
	"net/http"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

type forecastRequest struct {
	ForecastID         string `json:"forecast_id"`
	SourceID           string `json:"source_id"`
	SourceSequence     int64  `json:"source_sequence"`
	EpochNS            int64  `json:"epoch_ns"`
	ValidUntilNS       int64  `json:"valid_until_ns"`
	PreManeuverLowPPB  int64  `json:"pre_maneuver_low_ppb"`
	PreManeuverHighPPB int64  `json:"pre_maneuver_high_ppb"`
}

func (s *Server) writeForecast(writer http.ResponseWriter, request *http.Request) {
	version, err := expectedVersion(request)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	var input forecastRequest
	if err := decodeJSON(request, &input); err != nil {
		writeError(writer, request, err)
		return
	}
	result, err := s.engine.Store().WriteForecast(request.Context(), version,
		request.Header.Get("Idempotency-Key"), domain.Forecast{
			ID:                 input.ForecastID,
			EventID:            request.PathValue("id"),
			SourceID:           input.SourceID,
			SourceSequence:     input.SourceSequence,
			EpochNS:            input.EpochNS,
			ValidUntilNS:       input.ValidUntilNS,
			PreManeuverLowPPB:  input.PreManeuverLowPPB,
			PreManeuverHighPPB: input.PreManeuverHighPPB,
		}, s.engine.NowNS())
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, result)
}

type healthRequest struct {
	SnapshotID      string `json:"snapshot_id"`
	SatelliteID     string `json:"satellite_id"`
	SourceID        string `json:"source_id"`
	SourceSequence  int64  `json:"source_sequence"`
	ObservedAtNS    int64  `json:"observed_at_ns"`
	ThrusterEnabled bool   `json:"thruster_enabled"`
	AttitudeMode    string `json:"attitude_mode"`
	FuelMG          int64  `json:"fuel_mg"`
	MaxImpulseUMS   int64  `json:"max_impulse_um_s"`
}

func (s *Server) writeHealth(writer http.ResponseWriter, request *http.Request) {
	version, err := expectedVersion(request)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	var input healthRequest
	if err := decodeJSON(request, &input); err != nil {
		writeError(writer, request, err)
		return
	}
	result, err := s.engine.Store().WriteHealth(request.Context(), version,
		request.Header.Get("Idempotency-Key"), domain.HealthSnapshot{
			ID:              input.SnapshotID,
			EventID:         request.PathValue("id"),
			SatelliteID:     input.SatelliteID,
			SourceID:        input.SourceID,
			SourceSequence:  input.SourceSequence,
			ObservedAtNS:    input.ObservedAtNS,
			ThrusterEnabled: input.ThrusterEnabled,
			AttitudeMode:    input.AttitudeMode,
			FuelMG:          input.FuelMG,
			MaxImpulseUMS:   input.MaxImpulseUMS,
		}, s.engine.NowNS())
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, result)
}

type candidateRequest struct {
	CandidateID      string                      `json:"candidate_id"`
	ForecastID       string                      `json:"forecast_id"`
	SatelliteID      string                      `json:"satellite_id"`
	SourceID         string                      `json:"source_id"`
	SourceSequence   int64                       `json:"source_sequence"`
	ExecuteAtNS      int64                       `json:"execute_at_ns"`
	DeltaVUMS        int64                       `json:"delta_v_um_s"`
	FuelCostMG       int64                       `json:"fuel_cost_mg"`
	RequiredAttitude string                      `json:"required_attitude"`
	PostRiskLowPPB   int64                       `json:"post_risk_low_ppb"`
	PostRiskHighPPB  int64                       `json:"post_risk_high_ppb"`
	Constraints      domain.CandidateConstraints `json:"constraints"`
}

func (s *Server) writeCandidate(writer http.ResponseWriter, request *http.Request) {
	version, err := expectedVersion(request)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	var input candidateRequest
	if err := decodeJSON(request, &input); err != nil {
		writeError(writer, request, err)
		return
	}
	result, err := s.engine.Store().WriteCandidate(request.Context(), version,
		request.Header.Get("Idempotency-Key"), domain.ManeuverCandidate{
			ID:               input.CandidateID,
			EventID:          request.PathValue("id"),
			ForecastID:       input.ForecastID,
			SatelliteID:      input.SatelliteID,
			SourceID:         input.SourceID,
			SourceSequence:   input.SourceSequence,
			ExecuteAtNS:      input.ExecuteAtNS,
			DeltaVUMS:        input.DeltaVUMS,
			FuelCostMG:       input.FuelCostMG,
			RequiredAttitude: input.RequiredAttitude,
			PostRiskLowPPB:   input.PostRiskLowPPB,
			PostRiskHighPPB:  input.PostRiskHighPPB,
			Constraints:      input.Constraints,
		}, s.engine.NowNS())
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, result)
}
