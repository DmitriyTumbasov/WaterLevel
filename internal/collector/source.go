package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"waterlevel/internal/model"
)

type SourceRecord struct {
	Date        string `json:"dt"`
	TimeLabel   string `json:"tm"`
	StationID   string `json:"id_station"`
	StationName string `json:"nm"`
	Value       string `json:"v"`
	Latitude    string `json:"x"`
	Longitude   string `json:"y"`
}

type Client struct {
	HTTPClient *http.Client
}

func (c *Client) GetStationRecord(ctx context.Context, sourceURL, stationID string) (*SourceRecord, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, sourceURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("source returned %s", resp.Status)
	}

	var records []SourceRecord
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&records); err != nil {
		return nil, fmt.Errorf("decode source response: %w", err)
	}
	for i := range records {
		if records[i].StationID == stationID {
			return &records[i], nil
		}
	}
	return nil, nil
}

func ParseMeasurement(record SourceRecord) (model.Measurement, error) {
	date, err := time.Parse("02.01.2006", record.Date)
	if err != nil {
		return model.Measurement{}, fmt.Errorf("parse observation date: %w", err)
	}

	var timeLabel string
	for _, candidate := range strings.Split(record.TimeLabel, ",") {
		if candidate = strings.TrimSpace(candidate); candidate != "" {
			timeLabel = candidate
		}
	}
	if timeLabel == "" {
		return model.Measurement{}, fmt.Errorf("observation time is empty")
	}
	if len(timeLabel) != len("15:04") {
		return model.Measurement{}, fmt.Errorf("observation time must use HH:mm format")
	}
	observedTime, err := time.Parse("15:04", timeLabel)
	if err != nil {
		return model.Measurement{}, fmt.Errorf("parse observation time: %w", err)
	}

	level, err := parseFiniteFloat(record.Value)
	if err != nil {
		return model.Measurement{}, fmt.Errorf("parse water level: %w", err)
	}

	return model.Measurement{
		StationID:   record.StationID,
		StationName: record.StationName,
		Level:       level,
		ObservedAt: model.Time{Time: time.Date(
			date.Year(), date.Month(), date.Day(),
			observedTime.Hour(), observedTime.Minute(), 0, 0, time.UTC,
		)},
		Latitude:  parseOptionalFloat(record.Latitude),
		Longitude: parseOptionalFloat(record.Longitude),
	}, nil
}

func parseOptionalFloat(value string) *float64 {
	parsed, err := parseFiniteFloat(strings.TrimSpace(value))
	if err != nil {
		return nil
	}
	return &parsed
}

func parseFiniteFloat(value string) (float64, error) {
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, fmt.Errorf("value must be finite")
	}
	return parsed, nil
}
