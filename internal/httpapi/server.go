package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"waterlevel/internal/collector"
	"waterlevel/internal/model"
)

type Store interface {
	CheckConnection(ctx context.Context) error
	GetLatest(ctx context.Context) (*model.Measurement, error)
	GetHistory(ctx context.Context, from, to *model.Time) ([]model.HistoryPoint, error)
}

type Collector interface {
	CollectOnce(ctx context.Context) (bool, error)
}

type Handler struct {
	store     Store
	collector Collector
	logger    *log.Logger
	static    http.Handler
	mux       *http.ServeMux
}

func NewHandler(store Store, collector Collector, logger *log.Logger, static http.Handler) http.Handler {
	h := &Handler{
		store:     store,
		collector: collector,
		logger:    logger,
		static:    static,
		mux:       http.NewServeMux(),
	}
	h.mux.HandleFunc("GET /health", h.health)
	h.mux.HandleFunc("GET /api/water-level/latest", h.latest)
	h.mux.HandleFunc("GET /api/water-level/history", h.history)
	h.mux.HandleFunc("POST /api/water-level/collect", h.collect)
	if static != nil {
		h.mux.Handle("/", static)
	}
	return h.mux
}

func (h *Handler) health(w http.ResponseWriter, r *http.Request) {
	if err := h.store.CheckConnection(r.Context()); err != nil {
		h.logger.Printf("health check failed: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) latest(w http.ResponseWriter, r *http.Request) {
	measurement, err := h.store.GetLatest(r.Context())
	if err != nil {
		h.internalError(w, "get latest measurement", err)
		return
	}
	if measurement == nil {
		writeError(w, http.StatusNotFound, "measurement not found")
		return
	}
	writeJSON(w, http.StatusOK, measurement)
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	from, err := optionalTime(r, "from")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	to, err := optionalTime(r, "to")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	points, err := h.store.GetHistory(r.Context(), from, to)
	if err != nil {
		h.internalError(w, "get measurement history", err)
		return
	}
	writeJSON(w, http.StatusOK, points)
}

func (h *Handler) collect(w http.ResponseWriter, r *http.Request) {
	inserted, err := h.collector.CollectOnce(r.Context())
	if err != nil {
		var sourceError *collector.SourceError
		if errors.As(err, &sourceError) {
			h.logger.Printf("manual collection failed: %v", err)
			writeError(w, http.StatusBadGateway, "источник данных недоступен")
			return
		}
		h.internalError(w, "manual collection", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"inserted": inserted})
}

func (h *Handler) internalError(w http.ResponseWriter, action string, err error) {
	h.logger.Printf("%s: %v", action, err)
	writeError(w, http.StatusInternalServerError, "внутренняя ошибка сервера")
}

func optionalTime(r *http.Request, name string) (*model.Time, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return nil, nil
	}
	parsed, err := model.ParseTime(value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
