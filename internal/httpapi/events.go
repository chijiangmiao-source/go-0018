package httpapi

import (
	"net/http"
	"strconv"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

type createEventRequest struct {
	EventID                   string `json:"event_id"`
	PrimarySatelliteID        string `json:"primary_satellite_id"`
	SecondarySatelliteID      string `json:"secondary_satellite_id"`
	CollectFromNS             int64  `json:"collect_from_ns"`
	DecisionDeadlineNS        int64  `json:"decision_deadline_ns"`
	UplinkEndNS               int64  `json:"uplink_end_ns"`
	ForecastMaxAgeNS          int64  `json:"forecast_max_age_ns"`
	AuthorizationThresholdPPB int64  `json:"authorization_threshold_ppb"`
	MaxReevaluations          int    `json:"max_reevaluations,omitempty"`
}

func (s *Server) createEvent(writer http.ResponseWriter, request *http.Request) {
	var input createEventRequest
	if err := decodeJSON(request, &input); err != nil {
		writeError(writer, request, err)
		return
	}
	event, err := s.engine.Store().CreateEvent(request.Context(), domain.Event{
		ID:                     input.EventID,
		PrimarySatelliteID:     input.PrimarySatelliteID,
		SecondarySatelliteID:   input.SecondarySatelliteID,
		CollectFromNS:          input.CollectFromNS,
		DecisionDeadlineNS:     input.DecisionDeadlineNS,
		UplinkEndNS:            input.UplinkEndNS,
		ForecastMaxAgeNS:       input.ForecastMaxAgeNS,
		AuthorizationThreshold: input.AuthorizationThresholdPPB,
		MaxReevaluations:       input.MaxReevaluations,
	}, s.engine.NowNS())
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusCreated, event)
}

func (s *Server) getEvent(writer http.ResponseWriter, request *http.Request) {
	event, err := s.engine.Store().Event(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, event)
}

func (s *Server) listEvents(writer http.ResponseWriter, request *http.Request) {
	var state domain.EventState
	if raw := request.URL.Query().Get("state"); raw != "" {
		state = domain.EventState(raw)
	}
	limit := 50
	if raw := request.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value <= 0 {
			writeError(writer, request, domain.NewError(domain.ErrBadRequest, "limit must be positive"))
			return
		}
		limit = value
	}
	offset := 0
	if raw := request.URL.Query().Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			writeError(writer, request, domain.NewError(domain.ErrBadRequest, "offset cannot be negative"))
			return
		}
		offset = value
	}
	events, err := s.engine.Store().ListEvents(request.Context(), state, limit, offset)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"events": events,
		"limit":  limit,
		"offset": offset,
	})
}

type reopenRequest struct {
	DecisionDeadlineNS int64 `json:"decision_deadline_ns"`
}

func (s *Server) reopen(writer http.ResponseWriter, request *http.Request) {
	version, err := expectedVersion(request)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	var input reopenRequest
	if err := decodeJSON(request, &input); err != nil {
		writeError(writer, request, err)
		return
	}
	event, err := s.engine.Reopen(
		request.Context(), request.PathValue("id"), version, input.DecisionDeadlineNS,
	)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, event)
}
