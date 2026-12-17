package migration_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"waterlevel/internal/migration"
	"waterlevel/internal/model"
	"waterlevel/internal/storage"
)

const csvData = `id,station_id,station_name,level,observed_at,latitude,longitude,created_at
1,76556,Киров,123.45,2026-09-17 08:00:00,58.603595,49.668005,2026-09-17 08:01:02.123456
2,76556,Киров,124.00,2026-09-17 20:00:00,,,2026-09-17 20:01:02
`

func TestImportPostgresCSVIsRepeatable(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "waterlevel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	result, err := migration.ImportPostgresCSV(ctx, store.DB(), strings.NewReader(csvData))
	if err != nil {
		t.Fatal(err)
	}
	if result.Inserted != 2 || result.Skipped != 0 {
		t.Fatalf("unexpected result: %#v", result)
	}

	result, err = migration.ImportPostgresCSV(ctx, store.DB(), strings.NewReader(csvData))
	if err != nil {
		t.Fatal(err)
	}
	if result.Inserted != 0 || result.Skipped != 2 {
		t.Fatalf("unexpected repeated result: %#v", result)
	}

	latest, err := store.GetLatest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if latest == nil || latest.ID != 2 || latest.Level != 124 || latest.Latitude != nil {
		t.Fatalf("unexpected latest: %#v", latest)
	}
}

func TestImportPostgresCSVCoexistsWithNewServerData(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "waterlevel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	inserted, err := store.InsertIfNewer(ctx, model.Measurement{
		StationID:   "76556",
		StationName: "Киров",
		Level:       130,
		ObservedAt:  model.Time{Time: time.Date(2026, 9, 18, 8, 0, 0, 0, time.UTC)},
	})
	if err != nil || !inserted {
		t.Fatalf("insert new server measurement: inserted=%v err=%v", inserted, err)
	}

	result, err := migration.ImportPostgresCSV(ctx, store.DB(), strings.NewReader(csvData))
	if err != nil {
		t.Fatal(err)
	}
	if result.Inserted != 2 {
		t.Fatalf("ID collision caused data loss: %#v", result)
	}
	history, err := store.GetHistory(ctx, nil, nil)
	if err != nil || len(history) != 3 {
		t.Fatalf("history=%#v err=%v", history, err)
	}
}

func TestImportPostgresCSVRollsBackInvalidFile(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "waterlevel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	invalid := strings.Replace(csvData, "124.00", "not-a-number", 1)
	if _, err := migration.ImportPostgresCSV(ctx, store.DB(), strings.NewReader(invalid)); err == nil {
		t.Fatal("expected an error")
	}
	history, err := store.GetHistory(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 0 {
		t.Fatalf("partial import was committed: %#v", history)
	}
}

func TestImportPostgresCSVRejectsWrongHeader(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "waterlevel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	if _, err := migration.ImportPostgresCSV(ctx, store.DB(), strings.NewReader("foo,bar\n1,2\n")); err == nil {
		t.Fatal("expected an error")
	}
}
