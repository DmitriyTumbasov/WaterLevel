package model

import (
	"encoding/json"
	"fmt"
	"time"
)

const (
	apiTimeLayout      = "2006-01-02T15:04:05.999999999"
	databaseTimeLayout = "2006-01-02 15:04:05.999999999"
)

type Time struct {
	time.Time
}

func (t Time) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.Format(apiTimeLayout))
}

func (t Time) DatabaseValue() string {
	return t.Format(databaseTimeLayout)
}

func ParseTime(value string) (Time, error) {
	layouts := []string{
		apiTimeLayout,
		databaseTimeLayout,
		time.RFC3339,
		"2006-01-02",
	}
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return Time{Time: parsed}, nil
		}
	}
	return Time{}, fmt.Errorf("invalid timestamp %q", value)
}

type Measurement struct {
	ID          int64    `json:"id"`
	StationID   string   `json:"stationId"`
	StationName string   `json:"stationName"`
	Level       float64  `json:"level"`
	ObservedAt  Time     `json:"observedAt"`
	Latitude    *float64 `json:"latitude"`
	Longitude   *float64 `json:"longitude"`
	CreatedAt   Time     `json:"createdAt"`
}

type HistoryPoint struct {
	ObservedAt Time    `json:"observedAt"`
	Level      float64 `json:"level"`
}
