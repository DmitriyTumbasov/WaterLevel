package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"waterlevel/internal/collector"
	"waterlevel/internal/model"
)

type fakeStore struct {
	healthErr error
	latest    *model.Measurement
	history   []model.HistoryPoint
}

func (s *fakeStore) CheckConnection(context.Context) error { return s.healthErr }
func (s *fakeStore) GetLatest(context.Context) (*model.Measurement, error) {
	return s.latest, nil
}
func (s *fakeStore) GetHistory(context.Context, *model.Time, *model.Time) ([]model.HistoryPoint, error) {
	return s.history, nil
}

type fakeCollector struct {
	inserted bool
	err      error
}

func (c *fakeCollector) CollectOnce(context.Context) (bool, error) {
	return c.inserted, c.err
}

func TestHealth(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{name: "available", status: http.StatusOK},
		{name: "unavailable", err: errors.New("closed"), status: http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			handler := NewHandler(&fakeStore{healthErr: test.err}, &fakeCollector{}, testLogger(), nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
			if response.Code != test.status {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}

func TestLatestAndHistoryJSON(t *testing.T) {
	observedAt := model.Time{Time: time.Date(2026, 9, 17, 8, 0, 0, 0, time.UTC)}
	store := &fakeStore{
		latest:  &model.Measurement{ID: 1, StationID: "76556", Level: 123.45, ObservedAt: observedAt, CreatedAt: observedAt},
		history: []model.HistoryPoint{{ObservedAt: observedAt, Level: 123.45}},
	}
	handler := NewHandler(store, &fakeCollector{}, testLogger(), nil)

	latestResponse := httptest.NewRecorder()
	handler.ServeHTTP(latestResponse, httptest.NewRequest(http.MethodGet, "/api/water-level/latest", nil))
	var latest map[string]any
	if err := json.Unmarshal(latestResponse.Body.Bytes(), &latest); err != nil {
		t.Fatal(err)
	}
	if latestResponse.Code != http.StatusOK || latest["stationId"] != "76556" || latest["observedAt"] != "2026-09-17T08:00:00" {
		t.Fatalf("status=%d body=%s", latestResponse.Code, latestResponse.Body.String())
	}

	historyResponse := httptest.NewRecorder()
	handler.ServeHTTP(historyResponse, httptest.NewRequest(http.MethodGet, "/api/water-level/history?from=2026-09-17T00:00:00", nil))
	if historyResponse.Code != http.StatusOK || !strings.Contains(historyResponse.Body.String(), `"level":123.45`) {
		t.Fatalf("status=%d body=%s", historyResponse.Code, historyResponse.Body.String())
	}
}

func TestLatestNotFoundAndInvalidHistoryRange(t *testing.T) {
	handler := NewHandler(&fakeStore{}, &fakeCollector{}, testLogger(), nil)
	for path, expected := range map[string]int{
		"/api/water-level/latest":         http.StatusNotFound,
		"/api/water-level/history?from=x": http.StatusBadRequest,
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != expected {
			t.Fatalf("%s: status=%d expected=%d", path, response.Code, expected)
		}
	}
}

func TestCollectMapsSourceFailureToBadGateway(t *testing.T) {
	handler := NewHandler(&fakeStore{}, &fakeCollector{err: &collector.SourceError{Err: errors.New("offline")}}, testLogger(), nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/water-level/collect", nil))
	if response.Code != http.StatusBadGateway {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}

func testLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}
