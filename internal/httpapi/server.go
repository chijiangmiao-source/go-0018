package httpapi

import (
	"net/http"

	"leo-conjunction-uplink-arbiter/internal/adjudication"
)

type Server struct {
	engine *adjudication.Engine
	mux    *http.ServeMux
}

func New(engine *adjudication.Engine) *Server {
	server := &Server{engine: engine, mux: http.NewServeMux()}
	server.routes()
	return server
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health/live", s.live)
	s.mux.HandleFunc("GET /health/ready", s.ready)
	s.mux.HandleFunc("POST /api/v1/events", s.createEvent)
	s.mux.HandleFunc("GET /api/v1/events", s.listEvents)
	s.mux.HandleFunc("GET /api/v1/events/{id}", s.getEvent)
	s.mux.HandleFunc("POST /api/v1/events/{id}/forecasts", s.writeForecast)
	s.mux.HandleFunc("POST /api/v1/events/{id}/health-snapshots", s.writeHealth)
	s.mux.HandleFunc("POST /api/v1/events/{id}/candidates", s.writeCandidate)
	s.mux.HandleFunc("POST /api/v1/events/{id}/freeze", s.freeze)
	s.mux.HandleFunc("POST /api/v1/events/{id}/adjudicate", s.adjudicate)
	s.mux.HandleFunc("POST /api/v1/events/{id}/reopen", s.reopen)
	s.mux.HandleFunc("GET /api/v1/events/{id}/freeze-rounds/{round}", s.getFreezeRound)
	s.mux.HandleFunc("GET /api/v1/events/{id}/decision", s.getDecision)
	s.mux.HandleFunc("GET /api/v1/events/{id}/authorization", s.getAuthorization)
	s.mux.HandleFunc("GET /api/v1/events/{id}/audit", s.getAudit)
	s.mux.HandleFunc("GET /", s.static)
}

func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		writer.Header().Set("Cache-Control", "no-store")
		s.mux.ServeHTTP(writer, request)
	})
}

func (s *Server) live(writer http.ResponseWriter, request *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{
		"status":  "live",
		"service": "leo-conjunction-uplink-arbiter",
	})
}

func (s *Server) ready(writer http.ResponseWriter, request *http.Request) {
	if err := s.engine.Ready(request.Context()); err != nil {
		writeError(writer, request, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"status":            "ready",
		"recovery_complete": true,
		"algorithm_version": adjudication.AlgorithmVersion,
	})
}
