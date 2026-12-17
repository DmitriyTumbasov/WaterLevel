package collector

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"waterlevel/internal/model"
)

type MeasurementStore interface {
	InsertIfNewer(ctx context.Context, measurement model.Measurement) (bool, error)
}

type SourceError struct {
	Err error
}

func (e *SourceError) Error() string {
	return e.Err.Error()
}

func (e *SourceError) Unwrap() error {
	return e.Err
}

type Collector struct {
	Client    *Client
	Store     MeasurementStore
	SourceURL string
	StationID string
	Interval  time.Duration
	Logger    *log.Logger

	mu sync.Mutex
}

func (c *Collector) CollectOnce(ctx context.Context) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, err := c.Client.GetStationRecord(ctx, c.SourceURL, c.StationID)
	if err != nil {
		return false, &SourceError{Err: err}
	}
	if record == nil {
		c.Logger.Printf("station %s was not found in source response", c.StationID)
		return false, nil
	}

	measurement, err := ParseMeasurement(*record)
	if err != nil {
		return false, &SourceError{Err: err}
	}
	inserted, err := c.Store.InsertIfNewer(ctx, measurement)
	if err != nil {
		return false, fmt.Errorf("store measurement: %w", err)
	}

	if inserted {
		c.Logger.Printf("stored water level %.2f for %s", measurement.Level, measurement.ObservedAt.DatabaseValue())
	} else {
		c.Logger.Printf("skipped water level %.2f for %s; record is not newer", measurement.Level, measurement.ObservedAt.DatabaseValue())
	}
	return inserted, nil
}

func (c *Collector) Run(ctx context.Context) {
	c.collectSafely(ctx)
	ticker := time.NewTicker(c.Interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.collectSafely(ctx)
		}
	}
}

func (c *Collector) collectSafely(ctx context.Context) {
	if _, err := c.CollectOnce(ctx); err != nil && ctx.Err() == nil {
		c.Logger.Printf("water level collection failed: %v", err)
	}
}
