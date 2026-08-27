package httpapi

import (
	"net/http"

	"leo-conjunction-uplink-arbiter/internal/domain"
)

func (s *Server) freeze(writer http.ResponseWriter, request *http.Request) {
	frozen, err := s.engine.Freeze(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, frozen)
}

func (s *Server) adjudicate(writer http.ResponseWriter, request *http.Request) {
	decision, err := s.engine.Adjudicate(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(writer, request, err)
		return
	}
	event, err := s.engine.Store().Event(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"decision":           decision,
		"event_id":           event.ID,
		"event_version":      event.Version,
		"state":              event.State,
		"next_evaluation_ns": event.NextEvaluationNS,
	})
}

func (s *Server) getFreezeRound(writer http.ResponseWriter, request *http.Request) {
	round, err := positiveInt(request.PathValue("round"), "round")
	if err != nil {
		writeError(writer, request, err)
		return
	}
	frozen, err := s.engine.Store().FreezeRound(
		request.Context(), request.PathValue("id"), round,
	)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, frozen)
}

func (s *Server) getDecision(writer http.ResponseWriter, request *http.Request) {
	event, err := s.engine.Store().Event(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(writer, request, err)
		return
	}
	decision, err := s.engine.Store().Decision(request.Context(), event.ID, event.RoundNo)
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, decision)
}

func (s *Server) getAuthorization(writer http.ResponseWriter, request *http.Request) {
	authorization, err := s.engine.Store().Authorization(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, authorization)
}

func (s *Server) getAudit(writer http.ResponseWriter, request *http.Request) {
	entries, err := s.engine.Store().Audit(request.Context(), request.PathValue("id"))
	if err != nil {
		writeError(writer, request, err)
		return
	}
	if len(entries) == 0 {
		writeError(writer, request, domain.NewError(domain.ErrNotFound, "audit chain not found"))
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"event_id":   request.PathValue("id"),
		"entries":    entries,
		"chain_head": entries[len(entries)-1].Digest,
	})
}
