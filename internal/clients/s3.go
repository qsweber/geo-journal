package clients

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// MaxUploadBytes caps the size of a single photo upload.
const MaxUploadBytes = 50 * 1024 * 1024

// PhotoStorage stores photo bytes only. Every piece of a photo's metadata lives in its
// DynamoDB record, which points at the object by key.
type PhotoStorage interface {
	// PresignUpload returns a URL and form fields that let a browser POST exactly one object,
	// at key, directly to S3.
	PresignUpload(ctx context.Context, key string, expires time.Duration) (string, map[string]string, error)
	// PresignDownload returns a URL that lets a browser GET the object at key.
	PresignDownload(ctx context.Context, key string, expires time.Duration) (string, error)
	// DeleteObject deletes the object at key. Deleting a missing object succeeds.
	DeleteObject(ctx context.Context, key string) error
}

type s3PhotoStorage struct {
	bucket  string
	client  *s3.Client
	presign *s3.PresignClient
}

func NewS3PhotoStorage(bucket string, client *s3.Client) PhotoStorage {
	return &s3PhotoStorage{
		bucket:  bucket,
		client:  client,
		presign: s3.NewPresignClient(client),
	}
}

func (s *s3PhotoStorage) PresignUpload(ctx context.Context, key string, expires time.Duration) (string, map[string]string, error) {
	req, err := s.presign.PresignPostObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, func(opts *s3.PresignPostOptions) {
		opts.Expires = expires
		opts.Conditions = []interface{}{
			[]interface{}{"content-length-range", 1, MaxUploadBytes},
		}
	})
	if err != nil {
		return "", nil, fmt.Errorf("presign post object: %w", err)
	}
	return req.URL, req.Values, nil
}

func (s *s3PhotoStorage) PresignDownload(ctx context.Context, key string, expires time.Duration) (string, error) {
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return "", fmt.Errorf("presign get object: %w", err)
	}
	return req.URL, nil
}

func (s *s3PhotoStorage) DeleteObject(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete object: %w", err)
	}
	return nil
}
