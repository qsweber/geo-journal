package main

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/qsweber/geo-journal/internal/geo"
	"github.com/qsweber/geo-journal/internal/repositories"
)

type fakePhotos struct {
	pages   [][]repositories.Photo
	set     []string
	gone    map[string]bool
	setErr  error
	scanErr error
}

func (f *fakePhotos) CreatePendingPhoto(context.Context, repositories.NewPhoto, time.Time) (*repositories.Photo, error) {
	return nil, errors.New("not used")
}

func (f *fakePhotos) GetPhoto(context.Context, string, string) (*repositories.Photo, error) {
	return nil, errors.New("not used")
}

func (f *fakePhotos) MarkPhotoReady(context.Context, string, string, geo.Location) (bool, error) {
	return false, errors.New("not used")
}

func (f *fakePhotos) SetPhotoLocation(_ context.Context, userID, photoID string, _ geo.Location) (bool, error) {
	key := userID + "/" + photoID
	f.set = append(f.set, key)
	return !f.gone[key], f.setErr
}

func (f *fakePhotos) ListReadyPhotos(context.Context, string) ([]repositories.Photo, error) {
	return nil, errors.New("not used")
}

func (f *fakePhotos) DeletePhoto(context.Context, string, string) (bool, error) {
	return false, errors.New("not used")
}

func (f *fakePhotos) ScanPhotos(_ context.Context, visit func([]repositories.Photo) error) error {
	for _, page := range f.pages {
		if err := visit(page); err != nil {
			return err
		}
	}
	return f.scanErr
}

// fakeLocator finds nothing at 0,0 and a country everywhere else.
type fakeLocator struct{}

func (fakeLocator) Locate(lat, lng float64) geo.Location {
	if lat == 0 && lng == 0 {
		return geo.Location{Status: geo.StatusNoMatch, Version: geo.Version}
	}
	return geo.Location{Status: geo.StatusOK, Country: "US", Version: geo.Version}
}

func photo(id string, status repositories.PhotoStatus, lat float64, location *geo.Location) repositories.Photo {
	return repositories.Photo{UserID: "user-1", ID: id, Status: status, Latitude: lat, Longitude: lat, Location: location}
}

func testPhotos() *fakePhotos {
	return &fakePhotos{
		pages: [][]repositories.Photo{
			{
				photo("missing", repositories.PhotoStatusReady, 45, nil),
				photo("null-island", repositories.PhotoStatusReady, 0, nil),
				photo("old-version", repositories.PhotoStatusReady, 45, &geo.Location{Version: geo.Version - 1}),
			},
			{
				photo("current", repositories.PhotoStatusReady, 45, &geo.Location{Version: geo.Version}),
				photo("pending", repositories.PhotoStatusPending, 45, nil),
				photo("deleted", repositories.PhotoStatusReady, 45, nil),
			},
		},
		gone: map[string]bool{"user-1/deleted": true},
	}
}

func TestBackfill(t *testing.T) {
	photos := testPhotos()

	s, err := backfill(context.Background(), photos, fakeLocator{}, false, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"user-1/missing", "user-1/null-island", "user-1/old-version", "user-1/deleted"}
	if len(photos.set) != len(want) {
		t.Fatalf("set %v, want %v", photos.set, want)
	}
	for i := range want {
		if photos.set[i] != want[i] {
			t.Errorf("set %v, want %v", photos.set, want)
		}
	}
	if s != (summary{updated: 3, noMatch: 1, upToDate: 1, pending: 1, gone: 1}) {
		t.Errorf("summary = %+v", s)
	}
}

func TestBackfill_DryRunWritesNothing(t *testing.T) {
	photos := testPhotos()

	s, err := backfill(context.Background(), photos, fakeLocator{}, true, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(photos.set) != 0 {
		t.Errorf("set %v, want nothing", photos.set)
	}
	if s.updated != 4 || s.upToDate != 1 || s.pending != 1 {
		t.Errorf("summary = %+v", s)
	}
}

func TestBackfill_PropagatesErrors(t *testing.T) {
	wantErr := errors.New("boom")

	photos := testPhotos()
	photos.setErr = wantErr
	if _, err := backfill(context.Background(), photos, fakeLocator{}, false, io.Discard); !errors.Is(err, wantErr) {
		t.Errorf("set error = %v, want %v", err, wantErr)
	}

	photos = testPhotos()
	photos.scanErr = wantErr
	if _, err := backfill(context.Background(), photos, fakeLocator{}, false, io.Discard); !errors.Is(err, wantErr) {
		t.Errorf("scan error = %v, want %v", err, wantErr)
	}
}
