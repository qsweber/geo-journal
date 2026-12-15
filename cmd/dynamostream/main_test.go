package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

// captureLogs redirects the standard logger for the duration of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(previous) })
	return &buf
}

type fakeDeleter struct {
	deleted []string
	err     error
}

func (f *fakeDeleter) DeleteObject(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return f.err
}

func insertRecord(image map[string]events.DynamoDBAttributeValue) events.DynamoDBEventRecord {
	return events.DynamoDBEventRecord{EventName: "INSERT", Change: events.DynamoDBStreamRecord{NewImage: image}}
}

func removeRecord(image map[string]events.DynamoDBAttributeValue) events.DynamoDBEventRecord {
	return events.DynamoDBEventRecord{EventName: "REMOVE", Change: events.DynamoDBStreamRecord{OldImage: image}}
}

func userImage(id string) map[string]events.DynamoDBAttributeValue {
	return map[string]events.DynamoDBAttributeValue{
		"pk": events.NewStringAttribute("USER#" + id),
		"sk": events.NewStringAttribute("USER"),
		"id": events.NewStringAttribute(id),
	}
}

func photoImage(userID, photoID string) map[string]events.DynamoDBAttributeValue {
	return map[string]events.DynamoDBAttributeValue{
		"pk":     events.NewStringAttribute("USER#" + userID),
		"sk":     events.NewStringAttribute("PHOTO#" + photoID),
		"s3_key": events.NewStringAttribute(userID + "/" + photoID),
		"status": events.NewStringAttribute("READY"),
	}
}

func TestHandler_LogsNewUsers(t *testing.T) {
	logs := captureLogs(t)
	storage := &fakeDeleter{}

	event := events.DynamoDBEvent{Records: []events.DynamoDBEventRecord{
		insertRecord(userImage("user-1")),
		{EventName: "MODIFY", Change: events.DynamoDBStreamRecord{NewImage: userImage("user-2")}},
		insertRecord(photoImage("user-1", "photo-1")),
		insertRecord(userImage("user-3")),
	}}

	if err := newHandler(storage)(context.Background(), event); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	out := logs.String()
	for _, want := range []string{"new user created: id=user-1", "new user created: id=user-3"} {
		if !strings.Contains(out, want) {
			t.Errorf("logs missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "user-2") {
		t.Errorf("logs should not mention user-2:\n%s", out)
	}
	if len(storage.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", storage.deleted)
	}
}

func TestHandler_DeletesObjectsOfRemovedPhotos(t *testing.T) {
	captureLogs(t)
	storage := &fakeDeleter{}

	event := events.DynamoDBEvent{Records: []events.DynamoDBEventRecord{
		removeRecord(photoImage("user-1", "photo-1")),
		removeRecord(userImage("user-1")),
		removeRecord(photoImage("user-2", "photo-2")),
	}}

	if err := newHandler(storage)(context.Background(), event); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(storage.deleted) != 2 || storage.deleted[0] != "user-1/photo-1" || storage.deleted[1] != "user-2/photo-2" {
		t.Errorf("deleted %v, want [user-1/photo-1 user-2/photo-2]", storage.deleted)
	}
}

func TestHandler_DeleteFailureIsRetried(t *testing.T) {
	captureLogs(t)
	wantErr := errors.New("throttled")
	storage := &fakeDeleter{err: wantErr}

	event := events.DynamoDBEvent{Records: []events.DynamoDBEventRecord{removeRecord(photoImage("user-1", "photo-1"))}}

	if err := newHandler(storage)(context.Background(), event); !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestHandler_SkipsPhotoWithoutKey(t *testing.T) {
	captureLogs(t)
	storage := &fakeDeleter{}
	image := photoImage("user-1", "photo-1")
	delete(image, "s3_key")

	event := events.DynamoDBEvent{Records: []events.DynamoDBEventRecord{removeRecord(image)}}

	if err := newHandler(storage)(context.Background(), event); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(storage.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", storage.deleted)
	}
}

func TestHandler_ToleratesUnexpectedAttributeTypes(t *testing.T) {
	captureLogs(t)

	// A non-string sk would make DynamoDBAttributeValue.String panic if read directly.
	event := events.DynamoDBEvent{Records: []events.DynamoDBEventRecord{
		insertRecord(map[string]events.DynamoDBAttributeValue{
			"pk": events.NewStringAttribute("USER#x"),
			"sk": events.NewNumberAttribute("1"),
		}),
		insertRecord(map[string]events.DynamoDBAttributeValue{}),
		removeRecord(map[string]events.DynamoDBAttributeValue{"sk": events.NewNumberAttribute("1")}),
		removeRecord(nil),
	}}

	if err := newHandler(&fakeDeleter{})(context.Background(), event); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestStringAttribute(t *testing.T) {
	image := map[string]events.DynamoDBAttributeValue{
		"s": events.NewStringAttribute("value"),
		"n": events.NewNumberAttribute("1"),
	}

	if got := stringAttribute(image, "s"); got != "value" {
		t.Errorf("string attribute = %q, want %q", got, "value")
	}
	if got := stringAttribute(image, "n"); got != "" {
		t.Errorf("number attribute = %q, want empty", got)
	}
	if got := stringAttribute(image, "missing"); got != "" {
		t.Errorf("missing attribute = %q, want empty", got)
	}
}
