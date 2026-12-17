package storage_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"waterlevel/internal/model"
	"waterlevel/internal/storage"
)

func TestStoreInsertIfNewerAndRead(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "waterlevel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	base := model.Measurement{
		StationID:   "76556",
		StationName: "Киров",
		Level:       123.45,
		ObservedAt:  model.Time{Time: time.Date(2026, 9, 17, 8, 0, 0, 0, time.UTC)},
	}
	assertInsert(t, store, base, true)

	older := base
	older.ObservedAt = model.Time{Time: base.ObservedAt.Add(-time.Hour)}
	older.Level = 100
	assertInsert(t, store, older, false)
	assertInsert(t, store, base, false)

	newer := base
	newer.ObservedAt = model.Time{Time: base.ObservedAt.Add(time.Hour)}
	newer.Level = 125.5
	assertInsert(t, store, newer, true)

	otherStation := base
	otherStation.StationID = "other"
	otherStation.ObservedAt = model.Time{Time: base.ObservedAt.Add(-24 * time.Hour)}
	assertInsert(t, store, otherStation, true)

	latest, err := store.GetLatest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if latest == nil || latest.Level != 125.5 || latest.ID == 0 || latest.CreatedAt.IsZero() {
		t.Fatalf("unexpected latest: %#v", latest)
	}

	from := model.Time{Time: base.ObservedAt.Time}
	to := model.Time{Time: newer.ObservedAt.Time}
	history, err := store.GetHistory(ctx, &from, &to)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 || history[0].Level != 123.45 || history[1].Level != 125.5 {
		t.Fatalf("unexpected history: %#v", history)
	}
}

func TestStoreEmptyDatabase(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(ctx, filepath.Join(t.TempDir(), "empty.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	latest, err := store.GetLatest(ctx)
	if err != nil || latest != nil {
		t.Fatalf("latest=%#v err=%v", latest, err)
	}
	history, err := store.GetHistory(ctx, nil, nil)
	if err != nil || len(history) != 0 {
		t.Fatalf("history=%#v err=%v", history, err)
	}
}

func assertInsert(t *testing.T, store *storage.Store, measurement model.Measurement, expected bool) {
	t.Helper()
	inserted, err := store.InsertIfNewer(context.Background(), measurement)
	if err != nil {
		t.Fatal(err)
	}
	if inserted != expected {
		t.Fatalf("inserted=%v, expected %v for %s", inserted, expected, measurement.ObservedAt.DatabaseValue())
	}
}
