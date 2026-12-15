package main

import (
	"context"
	"errors"
	"io"
	"log"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/qsweber/geo-journal/internal/repositories"
)

func init() {
	log.SetOutput(io.Discard)
}

type fakePhotos struct {
	marked []string
	found  bool
	err    error
}

func (f *fakePhotos) CreatePendingPhoto(context.Context, repositories.NewPhoto, time.Time) (*repositories.Photo, error) {
	return nil, errors.New("not used")
}

func (f *fakePhotos) GetPhoto(context.Context, string, string) (*repositories.Photo, error) {
	return nil, errors.New("not used")
}

func (f *fakePhotos) MarkPhotoReady(_ context.Context, userID, photoID string) (bool, error) {
	f.marked = append(f.marked, userID+"/"+photoID)
	return f.found, f.err
}

func (f *fakePhotos) ListReadyPhotos(context.Context, string) ([]repositories.Photo, error) {
	return nil, errors.New("not used")
}

func (f *fakePhotos) DeletePhoto(context.Context, string, string) (bool, error) {
	return false, errors.New("not used")
}

type fakeDeleter struct {
	deleted []string
	err     error
}

func (f *fakeDeleter) DeleteObject(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return f.err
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

func TestHandler_MarksPhotoReady(t *testing.T) {
	photos := &fakePhotos{found: true}
	storage := &fakeDeleter{}

	if err := newHandler(photos, storage)(context.Background(), s3Event("user-1/photo-1")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(photos.marked) != 1 || photos.marked[0] != "user-1/photo-1" {
		t.Errorf("marked %v, want [user-1/photo-1]", photos.marked)
	}
	if len(storage.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", storage.deleted)
	}
}

func TestHandler_DecodesKeys(t *testing.T) {
	photos := &fakePhotos{found: true}

	if err := newHandler(photos, &fakeDeleter{})(context.Background(), s3Event("user%3A1/photo+1")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(photos.marked) != 1 || photos.marked[0] != "user:1/photo 1" {
		t.Errorf("marked %v, want [user:1/photo 1]", photos.marked)
	}
}

func TestHandler_DeletesOrphanedObject(t *testing.T) {
	photos := &fakePhotos{found: false}
	storage := &fakeDeleter{}

	if err := newHandler(photos, storage)(context.Background(), s3Event("user-1/photo-1")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(storage.deleted) != 1 || storage.deleted[0] != "user-1/photo-1" {
		t.Errorf("deleted %v, want [user-1/photo-1]", storage.deleted)
	}
}

func TestHandler_IgnoresUnexpectedKeys(t *testing.T) {
	photos := &fakePhotos{}
	storage := &fakeDeleter{}

	if err := newHandler(photos, storage)(context.Background(), s3Event("no-slash", "a/b/c", "%zz")); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(photos.marked) != 0 || len(storage.deleted) != 0 {
		t.Errorf("marked %v, deleted %v; want nothing", photos.marked, storage.deleted)
	}
}

func TestHandler_PropagatesErrors(t *testing.T) {
	wantErr := errors.New("boom")

	if err := newHandler(&fakePhotos{err: wantErr}, &fakeDeleter{})(context.Background(), s3Event("u/p")); !errors.Is(err, wantErr) {
		t.Errorf("mark error = %v, want %v", err, wantErr)
	}
	if err := newHandler(&fakePhotos{}, &fakeDeleter{err: wantErr})(context.Background(), s3Event("u/p")); !errors.Is(err, wantErr) {
		t.Errorf("delete error = %v, want %v", err, wantErr)
	}
}
