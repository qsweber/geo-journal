package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/qsweber/geo-journal/internal/clients"
	"github.com/qsweber/geo-journal/internal/repositories"
)

const (
	// uploadURLExpiry is how long the browser has to start its upload to S3.
	uploadURLExpiry = time.Hour
	// pendingPhotoTTL is how long a pending photo record lives if its upload never lands. It is
	// well past uploadURLExpiry, so a slow upload that started in time still finds its record.
	// When it expires, the stream Lambda deletes any object that did arrive.
	pendingPhotoTTL = 24 * time.Hour
	maxNameLength   = 255
)

// createPhotoInput is the request body. Coordinates are pointers so a missing one can be told
// apart from 0, which is a valid latitude and longitude.
type createPhotoInput struct {
	Name      string   `json:"name"`
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
	TakenAt   string   `json:"taken_at"`
}

type uploadOutput struct {
	URL       string            `json:"url"`
	Fields    map[string]string `json:"fields"`
	MaxBytes  int               `json:"max_bytes"`
	ExpiresAt string            `json:"expires_at"`
}

type createPhotoOutput struct {
	Photo  photoOutput  `json:"photo"`
	Upload uploadOutput `json:"upload"`
}

// CreatePhoto records a new photo's metadata as pending and returns a presigned form the
// browser uses to upload the photo's file straight to S3. The S3 upload Lambda marks the photo
// ready once the object lands.
//
// The form is signed before the record is written, and signing makes no network calls, so a
// failure here leaves nothing behind: either no record exists, or a pending record exists that
// will expire on its own.
func (s *ServerImpl) CreatePhoto(ctx context.Context, req Request) Response {
	claims, err := s.authenticateRequest(ctx, req)
	if err != nil {
		return errorResponse(401, err)
	}

	newPhoto, err := parseCreatePhotoInput(req.Body)
	if err != nil {
		return errorResponse(400, err)
	}
	newPhoto.UserID = claims.Subject
	newPhoto.ID = uuid.NewString()

	now := time.Now()
	uploadURL, fields, err := s.serviceContext.PhotoStorage.PresignUpload(ctx, repositories.PhotoS3Key(newPhoto.UserID, newPhoto.ID), uploadURLExpiry)
	if err != nil {
		return errorResponse(500, err)
	}

	photo, err := s.serviceContext.Repositories.Photos.CreatePendingPhoto(ctx, newPhoto, now.Add(pendingPhotoTTL))
	if err != nil {
		return errorResponse(500, err)
	}

	photoOut, err := s.newPhotoOutput(ctx, *photo)
	if err != nil {
		return errorResponse(500, err)
	}

	resp := jsonResponse(201, createPhotoOutput{
		Photo: photoOut,
		Upload: uploadOutput{
			URL:       uploadURL,
			Fields:    fields,
			MaxBytes:  clients.MaxUploadBytes,
			ExpiresAt: now.Add(uploadURLExpiry).UTC().Format(time.RFC3339),
		},
	})
	resp.Headers["Location"] = photosPrefix + newPhoto.ID
	return resp
}

func parseCreatePhotoInput(body string) (repositories.NewPhoto, error) {
	decoder := json.NewDecoder(bytes.NewReader([]byte(body)))
	decoder.DisallowUnknownFields()
	var input createPhotoInput
	if err := decoder.Decode(&input); err != nil {
		return repositories.NewPhoto{}, fmt.Errorf("invalid request body: %w", err)
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		return repositories.NewPhoto{}, errors.New("name is required")
	}
	if utf8.RuneCountInString(name) > maxNameLength {
		return repositories.NewPhoto{}, fmt.Errorf("name must be at most %d characters", maxNameLength)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return repositories.NewPhoto{}, errors.New("name must not contain control characters")
		}
	}

	if input.Latitude == nil || input.Longitude == nil {
		return repositories.NewPhoto{}, errors.New("latitude and longitude are required")
	}
	if *input.Latitude < -90 || *input.Latitude > 90 {
		return repositories.NewPhoto{}, errors.New("latitude must be between -90 and 90")
	}
	if *input.Longitude < -180 || *input.Longitude > 180 {
		return repositories.NewPhoto{}, errors.New("longitude must be between -180 and 180")
	}

	if input.TakenAt == "" {
		return repositories.NewPhoto{}, errors.New("taken_at is required")
	}
	takenAt, err := time.Parse(time.RFC3339, input.TakenAt)
	if err != nil {
		return repositories.NewPhoto{}, errors.New("taken_at must be an RFC 3339 timestamp, e.g. 2024-04-24T22:13:20Z")
	}

	return repositories.NewPhoto{
		Name:      name,
		Latitude:  *input.Latitude,
		Longitude: *input.Longitude,
		TakenAt:   takenAt.UTC(),
	}, nil
}
