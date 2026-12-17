package storage

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"waterlevel/internal/model"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	db.SetMaxOpenConns(1)

	store := &Store{db: db}
	if err := store.initialize(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func (s *Store) initialize(ctx context.Context) error {
	statements := []string{
		`PRAGMA journal_mode = WAL;`,
		`PRAGMA busy_timeout = 5000;`,
		`PRAGMA foreign_keys = ON;`,
		`CREATE TABLE IF NOT EXISTS water_level_measurements (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			station_id TEXT NOT NULL,
			station_name TEXT NOT NULL,
			level REAL NOT NULL,
			observed_at TEXT NOT NULL,
			latitude REAL,
			longitude REAL,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now'))
		);`,
		`CREATE UNIQUE INDEX IF NOT EXISTS ux_water_level_station_time
			ON water_level_measurements(station_id, observed_at);`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize sqlite database: %w", err)
		}
	}
	return nil
}

func (s *Store) CheckConnection(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *Store) InsertIfNewer(ctx context.Context, measurement model.Measurement) (bool, error) {
	const query = `
		INSERT INTO water_level_measurements
			(station_id, station_name, level, observed_at, latitude, longitude)
		SELECT ?, ?, ?, ?, ?, ?
		WHERE NOT EXISTS (
			SELECT 1 FROM water_level_measurements
			WHERE station_id = ? AND observed_at >= ?
		)
		ON CONFLICT(station_id, observed_at) DO NOTHING;`

	result, err := s.db.ExecContext(ctx, query,
		measurement.StationID,
		measurement.StationName,
		measurement.Level,
		measurement.ObservedAt.DatabaseValue(),
		measurement.Latitude,
		measurement.Longitude,
		measurement.StationID,
		measurement.ObservedAt.DatabaseValue(),
	)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

func (s *Store) GetLatest(ctx context.Context) (*model.Measurement, error) {
	const query = `
		SELECT id, station_id, station_name, level, observed_at, latitude, longitude, created_at
		FROM water_level_measurements
		ORDER BY observed_at DESC, id DESC
		LIMIT 1;`

	row := s.db.QueryRowContext(ctx, query)
	measurement, err := scanMeasurement(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &measurement, nil
}

func (s *Store) GetHistory(ctx context.Context, from, to *model.Time) ([]model.HistoryPoint, error) {
	const query = `
		SELECT observed_at, level
		FROM water_level_measurements
		WHERE (? IS NULL OR observed_at >= ?)
		  AND (? IS NULL OR observed_at <= ?)
		ORDER BY observed_at;`

	var fromValue, toValue any
	if from != nil {
		fromValue = from.DatabaseValue()
	}
	if to != nil {
		toValue = to.DatabaseValue()
	}

	rows, err := s.db.QueryContext(ctx, query, fromValue, fromValue, toValue, toValue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	points := make([]model.HistoryPoint, 0)
	for rows.Next() {
		var point model.HistoryPoint
		var observedAt string
		if err := rows.Scan(&observedAt, &point.Level); err != nil {
			return nil, err
		}
		point.ObservedAt, err = model.ParseTime(observedAt)
		if err != nil {
			return nil, err
		}
		points = append(points, point)
	}
	return points, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanMeasurement(row scanner) (model.Measurement, error) {
	var measurement model.Measurement
	var observedAt, createdAt string
	var latitude, longitude sql.NullFloat64
	if err := row.Scan(
		&measurement.ID,
		&measurement.StationID,
		&measurement.StationName,
		&measurement.Level,
		&observedAt,
		&latitude,
		&longitude,
		&createdAt,
	); err != nil {
		return model.Measurement{}, err
	}

	var err error
	measurement.ObservedAt, err = model.ParseTime(observedAt)
	if err != nil {
		return model.Measurement{}, err
	}
	measurement.CreatedAt, err = model.ParseTime(createdAt)
	if err != nil {
		return model.Measurement{}, err
	}
	if latitude.Valid {
		measurement.Latitude = &latitude.Float64
	}
	if longitude.Valid {
		measurement.Longitude = &longitude.Float64
	}
	return measurement, nil
}
