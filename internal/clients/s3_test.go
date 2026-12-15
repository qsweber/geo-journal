package clients

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func newTestStorage() PhotoStorage {
	client := s3.New(s3.Options{
		Region:      "us-west-2",
		Credentials: credentials.NewStaticCredentialsProvider("AKIDEXAMPLE", "secret", ""),
	})
	return NewS3PhotoStorage("test-bucket", client)
}

// Presigning is local signing, so these tests make no network calls.
func TestPresignUpload(t *testing.T) {
	url, fields, err := newTestStorage().PresignUpload(context.Background(), "user-1/photo-1", time.Hour)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(url, "test-bucket") {
		t.Errorf("url = %q, want the bucket's endpoint", url)
	}
	if fields["key"] != "user-1/photo-1" {
		t.Errorf("key = %q", fields["key"])
	}
	for field := range fields {
		if strings.HasPrefix(field, "x-amz-meta-") {
			t.Errorf("upload form carries S3 metadata field %q", field)
		}
	}

	policy, err := base64.StdEncoding.DecodeString(fields["policy"])
	if err != nil {
		t.Fatalf("policy is not base64: %v", err)
	}
	for _, want := range []string{`"test-bucket"`, `"user-1/photo-1"`, `["content-length-range",1,52428800]`} {
		if !strings.Contains(string(policy), want) {
			t.Errorf("policy %s is missing %s", policy, want)
		}
	}
}

func TestPresignDownload(t *testing.T) {
	url, err := newTestStorage().PresignDownload(context.Background(), "user-1/photo-1", time.Hour)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(url, "user-1/photo-1") || !strings.Contains(url, "X-Amz-Signature=") {
		t.Errorf("url = %q", url)
	}
}
