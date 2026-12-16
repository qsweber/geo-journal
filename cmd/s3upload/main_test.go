package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/qsweber/geo-journal/internal/geo"
	"github.com/qsweber/geo-journal/internal/repositories"
)

func init() {
	log.SetOutput(io.Discard)
}

type markCall struct {
	key      string
	location geo.Location
}

type fakePhotos struct {
	// photos maps "<user>/<photo>" to the record GetPhoto returns; missing keys return nil.
	photos  map[string]*repositories.Photo
	getErr  error
	marked  []markCall
	found   bool
	markErr error
}

func (f *fakePhotos) CreatePendingPhoto(context.Context, repositories.NewPhoto, time.Time) (*repositories.Photo, error) {
	return nil, errors.New("not used")
}

func (f *fakePhotos) GetPhoto(_ context.Context, userID, photoID string) (*repositories.Photo, error) {
	return f.photos[userID+"/"+photoID], f.getErr
}

func (f *fakePhotos) MarkPhotoReady(_ context.Context, userID, photoID string, location geo.Location) (bool, error) {
	f.marked = append(f.marked, markCall{userID + "/" + photoID, location})
	return f.found, f.markErr
}

func (f *fakePhotos) SetPhotoLocation(context.Context, string, string, geo.Location) (bool, error) {
	return false, errors.New("not used")
}

func (f *fakePhotos) ListReadyPhotos(context.Context, string) ([]repositories.Photo, error) {
	return nil, errors.New("not used")
}

func (f *fakePhotos) DeletePhoto(context.Context, string, string) (bool, error) {
	return false, errors.New("not used")
}

func (f *fakePhotos) ScanPhotos(context.Context, func([]repositories.Photo) error) error {
	return errors.New("not used")
}

type fakeDeleter struct {
	deleted []string
	err     error
}

func (f *fakeDeleter) DeleteObject(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return f.err
}

// fakeLocator places every point in a country named after its coordinates.
type fakeLocator struct{}

func (fakeLocator) Locate(lat, lng float64) geo.Location {
	return geo.Location{Status: geo.StatusOK, CountryName: fmt.Sprintf("%v,%v", lat, lng)}
}

func photoAt(userID, photoID string, lat, lng float64) *repositories.Photo {
	return &repositories.Photo{UserID: userID, ID: photoID, Latitude: lat, Longitude: lng}
}

func s3Event(keys ...string) events.S3Event {
	var event events.S3Event
	for _, key := range keys {
		var record events.S3EventRecord
		record.S3.Object.Key = key
		event.Records = append(event.Records, record)
	}
	return event
}

func TestHandler_MarksPhotoReadyWithItsLocation(t *testing.T) {
	photos := &fakePhotos{
		photos: map[string]*repositories.Photo{"user-1/photo-1": photoAt("user-1", "photo-1", 45, -122)},
		found:  true,
	}
	storage := &fakeDeleter{}

	if err := newHandler(photos, storage, fakeLocator{})(context.Background(), s3Event("user-1/photo-1")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(photos.marked) != 1 || photos.marked[0].key != "user-1/photo-1" {
		t.Fatalf("marked %v, want user-1/photo-1", photos.marked)
	}
	if got, want := photos.marked[0].location, (fakeLocator{}).Locate(45, -122); got != want {
		t.Errorf("location = %+v, want %+v", got, want)
	}
	if len(storage.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", storage.deleted)
	}
}

func TestHandler_DecodesKeys(t *testing.T) {
	photos := &fakePhotos{
		photos: map[string]*repositories.Photo{"user:1/photo 1": photoAt("user:1", "photo 1", 0, 0)},
		found:  true,
	}

	if err := newHandler(photos, &fakeDeleter{}, fakeLocator{})(context.Background(), s3Event("user%3A1/photo+1")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(photos.marked) != 1 || photos.marked[0].key != "user:1/photo 1" {
		t.Errorf("marked %v, want user:1/photo 1", photos.marked)
	}
}

func TestHandler_DeletesObjectWithNoRecord(t *testing.T) {
	photos := &fakePhotos{}
	storage := &fakeDeleter{}

	if err := newHandler(photos, storage, fakeLocator{})(context.Background(), s3Event("user-1/photo-1")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(photos.marked) != 0 {
		t.Errorf("marked %v, want nothing", photos.marked)
	}
	if len(storage.deleted) != 1 || storage.deleted[0] != "user-1/photo-1" {
		t.Errorf("deleted %v, want [user-1/photo-1]", storage.deleted)
	}
}

func TestHandler_DeletesObjectWhenRecordGoesBeforeTheWrite(t *testing.T) {
	photos := &fakePhotos{
		photos: map[string]*repositories.Photo{"user-1/photo-1": photoAt("user-1", "photo-1", 0, 0)},
		found:  false,
	}
	storage := &fakeDeleter{}

	if err := newHandler(photos, storage, fakeLocator{})(context.Background(), s3Event("user-1/photo-1")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(storage.deleted) != 1 || storage.deleted[0] != "user-1/photo-1" {
		t.Errorf("deleted %v, want [user-1/photo-1]", storage.deleted)
	}
}

func TestHandler_IgnoresUnexpectedKeys(t *testing.T) {
	photos := &fakePhotos{}
	storage := &fakeDeleter{}

	if err := newHandler(photos, storage, fakeLocator{})(context.Background(), s3Event("no-slash", "a/b/c", "%zz")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(photos.marked) != 0 || len(storage.deleted) != 0 {
		t.Errorf("marked %v, deleted %v; want nothing", photos.marked, storage.deleted)
	}
}

func TestHandler_PropagatesErrors(t *testing.T) {
	wantErr := errors.New("boom")
	ready := map[string]*repositories.Photo{"u/p": photoAt("u", "p", 0, 0)}

	if err := newHandler(&fakePhotos{getErr: wantErr}, &fakeDeleter{}, fakeLocator{})(context.Background(), s3Event("u/p")); !errors.Is(err, wantErr) {
		t.Errorf("get error = %v, want %v", err, wantErr)
	}
	if err := newHandler(&fakePhotos{photos: ready, markErr: wantErr}, &fakeDeleter{}, fakeLocator{})(context.Background(), s3Event("u/p")); !errors.Is(err, wantErr) {
		t.Errorf("mark error = %v, want %v", err, wantErr)
	}
	if err := newHandler(&fakePhotos{}, &fakeDeleter{err: wantErr}, fakeLocator{})(context.Background(), s3Event("u/p")); !errors.Is(err, wantErr) {
		t.Errorf("delete error = %v, want %v", err, wantErr)
	}
}
