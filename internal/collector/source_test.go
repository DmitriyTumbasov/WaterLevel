package collector

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGetStationRecordFindsRequestedStation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"dt":"17.09.2026","tm":"08:00","id_station":"76550","nm":"Котельнич","v":"100"},
			{"dt":"17.09.2026","tm":"08:00","id_station":"76556","nm":"Киров","v":"123.45"}
		]`))
	}))
	defer server.Close()

	client := Client{HTTPClient: server.Client()}
	record, err := client.GetStationRecord(context.Background(), server.URL, "76556")
	if err != nil {
		t.Fatal(err)
	}
	if record == nil || record.StationName != "Киров" || record.Value != "123.45" {
		t.Fatalf("unexpected record: %#v", record)
	}
}

func TestGetStationRecordReturnsNilWhenStationIsAbsent(t *testing.T) {
	for _, body := range []string{`[]`, `null`, `[{"id_station":"other"}]`} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			defer server.Close()

			client := Client{HTTPClient: server.Client()}
			record, err := client.GetStationRecord(context.Background(), server.URL, "76556")
			if err != nil || record != nil {
				t.Fatalf("record=%#v err=%v", record, err)
			}
		})
	}
}

func TestGetStationRecordRejectsHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	client := Client{HTTPClient: server.Client()}
	if _, err := client.GetStationRecord(context.Background(), server.URL, "76556"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestGetStationRecordHonorsTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()

	httpClient := server.Client()
	httpClient.Timeout = 20 * time.Millisecond
	client := Client{HTTPClient: httpClient}
	_, err := client.GetStationRecord(context.Background(), server.URL, "76556")
	if err == nil {
		t.Fatal("expected timeout")
	}
}

func TestParseMeasurement(t *testing.T) {
	record := SourceRecord{
		Date:        "17.09.2026",
		TimeLabel:   "08:00, 20:00, ",
		StationID:   "76556",
		StationName: "Киров",
		Value:       "123.45",
		Latitude:    "58.603595",
		Longitude:   "49.668005",
	}
	measurement, err := ParseMeasurement(record)
	if err != nil {
		t.Fatal(err)
	}
	if got := measurement.ObservedAt.DatabaseValue(); got != "2026-09-17 20:00:00" {
		t.Fatalf("observed at %q", got)
	}
	if measurement.Level != 123.45 || measurement.Latitude == nil || *measurement.Latitude != 58.603595 {
		t.Fatalf("unexpected measurement: %#v", measurement)
	}
}

func TestParseMeasurementRejectsInvalidInput(t *testing.T) {
	valid := SourceRecord{Date: "17.09.2026", TimeLabel: "08:00", Value: "123.45"}
	tests := map[string]func(*SourceRecord){
		"date":       func(r *SourceRecord) { r.Date = "2026-09-17" },
		"time":       func(r *SourceRecord) { r.TimeLabel = "8:00" },
		"empty time": func(r *SourceRecord) { r.TimeLabel = " , " },
		"level":      func(r *SourceRecord) { r.Value = "123,45" },
		"not finite": func(r *SourceRecord) { r.Value = "NaN" },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			record := valid
			change(&record)
			if _, err := ParseMeasurement(record); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestSourceErrorUnwrap(t *testing.T) {
	cause := errors.New("source failed")
	if !errors.Is(&SourceError{Err: cause}, cause) {
		t.Fatal("source error does not unwrap")
	}
}
