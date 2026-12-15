package main

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/qsweber/geo-journal/internal/clients"
	"github.com/qsweber/geo-journal/internal/repositories"
)

// ObjectDeleter is the part of clients.PhotoStorage this Lambda uses.
type ObjectDeleter interface {
	DeleteObject(ctx context.Context, key string) error
}

type uploadHandler func(ctx context.Context, event events.S3Event) error

// newHandler returns the upload bucket's ObjectCreated consumer. It marks the photo whose
// object just landed as READY. If the photo's record is gone (it expired, or the user deleted
// it, before the upload finished), nothing points at the object any more, so it is deleted.
//
// Errors are returned so Lambda retries the asynchronous invocation. If every retry fails the
// record stays PENDING until its TTL expires, and the stream Lambda then deletes the object.
func newHandler(photos repositories.PhotosRepository, storage ObjectDeleter) uploadHandler {
	return func(ctx context.Context, event events.S3Event) error {
		for _, record := range event.Records {
			// Keys in S3 event notifications are URL-encoded.
			key, err := url.QueryUnescape(record.S3.Object.Key)
			if err != nil {
				log.Printf("ignoring object with an undecodable key %q: %v", record.S3.Object.Key, err)
				continue
			}

			userID, photoID, ok := repositories.ParsePhotoS3Key(key)
			if !ok {
				log.Printf("ignoring object outside the <user>/<photo> layout: key=%s", key)
				continue
			}

			found, err := photos.MarkPhotoReady(ctx, userID, photoID)
			if err != nil {
				return fmt.Errorf("mark photo %s ready: %w", key, err)
			}
			if found {
				log.Printf("photo ready: key=%s", key)
				continue
			}

			if err := storage.DeleteObject(ctx, key); err != nil {
				return fmt.Errorf("delete orphaned object %s: %w", key, err)
			}
			log.Printf("deleted object with no photo record: key=%s", key)
		}
		return nil
	}
}

func main() {
	tableName := os.Getenv("RECORDS_TABLE")
	if tableName == "" {
		log.Fatalf("RECORDS_TABLE environment variable is not set")
	}
	bucket := os.Getenv("UPLOAD_BUCKET")
	if bucket == "" {
		log.Fatalf("UPLOAD_BUCKET environment variable is not set")
	}

	cfg, err := awsconfig.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("Failed to load AWS config: %v", err)
	}

	lambda.Start(newHandler(
		repositories.NewPhotosRepository(tableName, dynamodb.NewFromConfig(cfg)),
		clients.NewS3PhotoStorage(bucket, s3.NewFromConfig(cfg)),
	))
}
