package migration

import (
	"context"
	"database/sql"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"

	"waterlevel/internal/model"
)

var postgresHeader = []string{
	"id", "station_id", "station_name", "level", "observed_at", "latitude", "longitude", "created_at",
}

type ImportResult struct {
	Inserted int
	Skipped  int
}

func ImportPostgresCSV(ctx context.Context, db *sql.DB, input io.Reader) (ImportResult, error) {
	reader := csv.NewReader(input)
	header, err := reader.Read()
	if err != nil {
		return ImportResult{}, fmt.Errorf("read CSV header: %w", err)
	}
	if !slices.Equal(header, postgresHeader) {
		return ImportResult{}, fmt.Errorf("unexpected CSV header %v", header)
	}
	reader.FieldsPerRecord = len(postgresHeader)

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ImportResult{}, err
	}
	defer tx.Rollback()

	statement, err := tx.PrepareContext(ctx, `
		INSERT INTO water_level_measurements
			(station_id, station_name, level, observed_at, latitude, longitude, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(station_id, observed_at) DO NOTHING;`)
	if err != nil {
		return ImportResult{}, err
	}
	defer statement.Close()

	var result ImportResult
	for rowNumber := 2; ; rowNumber++ {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ImportResult{}, fmt.Errorf("read CSV row %d: %w", rowNumber, err)
		}

		values, err := parseRecord(record)
		if err != nil {
			return ImportResult{}, fmt.Errorf("parse CSV row %d: %w", rowNumber, err)
		}
		execResult, err := statement.ExecContext(ctx, values...)
		if err != nil {
			return ImportResult{}, fmt.Errorf("insert CSV row %d: %w", rowNumber, err)
		}
		rows, err := execResult.RowsAffected()
		if err != nil {
			return ImportResult{}, err
		}
		if rows == 1 {
			result.Inserted++
		} else {
			result.Skipped++
		}
	}

	if err := statement.Close(); err != nil {
		return ImportResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ImportResult{}, err
	}
	return result, nil
}

func parseRecord(record []string) ([]any, error) {
	id, err := strconv.ParseInt(record[0], 10, 64)
	if err != nil || id <= 0 {
		return nil, fmt.Errorf("invalid id %q", record[0])
	}
	if record[1] == "" {
		return nil, fmt.Errorf("station_id is empty")
	}
	level, err := strconv.ParseFloat(record[3], 64)
	if err != nil || math.IsNaN(level) || math.IsInf(level, 0) {
		return nil, fmt.Errorf("invalid level %q", record[3])
	}
	observedAt, err := model.ParseTime(record[4])
	if err != nil {
		return nil, err
	}
	latitude, err := optionalFloat(record[5])
	if err != nil {
		return nil, fmt.Errorf("invalid latitude: %w", err)
	}
	longitude, err := optionalFloat(record[6])
	if err != nil {
		return nil, fmt.Errorf("invalid longitude: %w", err)
	}
	createdAt, err := model.ParseTime(record[7])
	if err != nil {
		return nil, err
	}

	return []any{
		record[1], record[2], level, observedAt.DatabaseValue(), latitude, longitude, createdAt.DatabaseValue(),
	}, nil
}

func optionalFloat(value string) (any, error) {
	if value == "" {
		return nil, nil
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return nil, fmt.Errorf("invalid number %q", value)
	}
	return parsed, nil
}
