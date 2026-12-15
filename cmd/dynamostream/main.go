package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/qsweber/geo-journal/internal/clients"
	"github.com/qsweber/geo-journal/internal/repositories"
)

// ObjectDeleter is the part of clients.PhotoStorage this Lambda uses.
type ObjectDeleter interface {
	DeleteObject(ctx context.Context, key string) error
}

type streamHandler func(ctx context.Context, event events.DynamoDBEvent) error

// newHandler returns the records table's stream consumer. It handles:
//
//   - INSERT of a USER record: logs the new user.
//   - REMOVE of a PHOTO# record: deletes the photo's S3 object. A photo record is removed when
//     the user deletes it, or when DynamoDB expires a PENDING record whose upload never
//     confirmed. Either way, its object (if one ever arrived) must go too, so this is the
//     only place photo objects are deleted.
//
// A failed delete returns an error so the event source mapping retries the record. Deleting
// an object that doesn't exist succeeds, so retries are safe.
func newHandler(storage ObjectDeleter) streamHandler {
	return func(ctx context.Context, event events.DynamoDBEvent) error {
		for _, record := range event.Records {
			switch record.EventName {
			case "INSERT":
				image := record.Change.NewImage
				if stringAttribute(image, repositories.SortKeyAttribute) == repositories.UserSortKey {
					log.Printf("new user created: id=%s", stringAttribute(image, "id"))
				}
			case "REMOVE":
				image := record.Change.OldImage
				if !strings.HasPrefix(stringAttribute(image, repositories.SortKeyAttribute), repositories.PhotoSortKeyPrefix) {
					continue
				}
				key := stringAttribute(image, "s3_key")
				if key == "" {
					log.Printf("removed photo record has no s3_key: pk=%s sk=%s",
						stringAttribute(image, repositories.PartitionKeyAttribute), stringAttribute(image, repositories.SortKeyAttribute))
					continue
				}
				if err := storage.DeleteObject(ctx, key); err != nil {
					return fmt.Errorf("delete object for removed photo %s: %w", key, err)
				}
				log.Printf("deleted object for removed photo: key=%s status=%s", key, stringAttribute(image, "status"))
			}
		}

		return nil
	}
}

// stringAttribute returns the named string attribute, or "" if it is absent or not a string
// (DynamoDBAttributeValue.String panics on a type mismatch).
func stringAttribute(image map[string]events.DynamoDBAttributeValue, name string) string {
	value, ok := image[name]
	if !ok || value.DataType() != events.DataTypeString {
		return ""
	}
	return value.String()
}

func main() {
	bucket := os.Getenv("UPLOAD_BUCKET")
	if bucket == "" {
		log.Fatalf("UPLOAD_BUCKET environment variable is not set")
	}

	cfg, err := awsconfig.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("Failed to load AWS config: %v", err)
	}

	lambda.Start(newHandler(clients.NewS3PhotoStorage(bucket, s3.NewFromConfig(cfg))))
}
