package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/qsweber/geo-journal/internal/repositories"
)

const (
	// uploadURLExpiry is how long the browser has to start its upload to S3.
	uploadURLExpiry = time.Hour
	// pendingPhotoTTL is how long a PENDING photo record lives if its upload never lands.
	// It is well past uploadURLExpiry, so a slow upload that started in time still finds its
	// record. When it expires, the stream Lambda deletes any object that did arrive.
	pendingPhotoTTL = 24 * time.Hour
	maxNameLength   = 255
)

type createImageInput struct {
	Name      string
	Latitude  string
	Longitude string
	TakenAt   time.Time
}

type createImageOutput struct {
	ID   string            `json:"id"`
	URL  string            `json:"url"`
	Data map[string]string `json:"data"`
}

// CreateImage records a new photo's metadata as PENDING and returns a presigned form the
// browser uses to upload the photo's bytes straight to S3. The S3 upload Lambda marks the
// photo READY once the object lands; until then it isn't listed.
//
// The form is signed before the record is written, and signing makes no network calls, so
// a failure here leaves nothing behind: either no record exists, or a PENDING record exists
// that will expire on its own.
func (s *ServerImpl) CreateImage(ctx context.Context, req Request) Response {
	claims, err := s.authenticateRequest(ctx, req)
	if err != nil {
		return errorResponse(401, err)
	}

	input, err := parseCreateImageInput(req)
	if err != nil {
		return errorResponse(400, err)
	}

	photoID := uuid.NewString()
	uploadURL, fields, err := s.serviceContext.PhotoStorage.PresignUpload(ctx, repositories.PhotoS3Key(claims.Subject, photoID), uploadURLExpiry)
	if err != nil {
		return errorResponse(500, err)
	}

	_, err = s.serviceContext.Repositories.Photos.CreatePendingPhoto(ctx, repositories.NewPhoto{
		UserID:    claims.Subject,
		ID:        photoID,
		Name:      input.Name,
		Latitude:  input.Latitude,
		Longitude: input.Longitude,
		TakenAt:   input.TakenAt,
	}, time.Now().Add(pendingPhotoTTL))
	if err != nil {
		return errorResponse(500, err)
	}

	return jsonResponse(200, createImageOutput{ID: photoID, URL: uploadURL, Data: fields})
}

// parseCreateImageInput reads the form-encoded body (name, latitude, longitude, taken_at).
func parseCreateImageInput(req Request) (createImageInput, error) {
	contentType := strings.ToLower(header(req, "Content-Type"))
	if !strings.HasPrefix(contentType, "application/x-www-form-urlencoded") {
		return createImageInput{}, errors.New("content type must be application/x-www-form-urlencoded")
	}
	form, err := url.ParseQuery(req.Body)
	if err != nil {
		return createImageInput{}, fmt.Errorf("invalid form body: %w", err)
	}

	name := strings.TrimSpace(form.Get("name"))
	latitude := strings.TrimSpace(form.Get("latitude"))
	longitude := strings.TrimSpace(form.Get("longitude"))
	takenAt := strings.TrimSpace(form.Get("taken_at"))
	if name == "" || latitude == "" || longitude == "" || takenAt == "" {
		return createImageInput{}, errors.New("latitude, longitude, taken_at and name are required")
	}

	if utf8.RuneCountInString(name) > maxNameLength {
		return createImageInput{}, fmt.Errorf("name must be at most %d characters", maxNameLength)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return createImageInput{}, errors.New("name must not contain control characters")
		}
	}
	if err := validateCoordinate(latitude, 90); err != nil {
		return createImageInput{}, fmt.Errorf("latitude %w", err)
	}
	if err := validateCoordinate(longitude, 180); err != nil {
		return createImageInput{}, fmt.Errorf("longitude %w", err)
	}
	takenAtSeconds, err := strconv.ParseInt(takenAt, 10, 64)
	if err != nil {
		return createImageInput{}, errors.New("taken_at must be a unix timestamp in seconds")
	}

	return createImageInput{
		Name:      name,
		Latitude:  latitude,
		Longitude: longitude,
		TakenAt:   time.Unix(takenAtSeconds, 0).UTC(),
	}, nil
}

// validateCoordinate checks that value is a decimal number within [-limit, limit]. The
// original string is what gets stored, so the client's precision is kept.
func validateCoordinate(value string, limit float64) error {
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return errors.New("must be a decimal number")
	}
	if parsed < -limit || parsed > limit {
		return fmt.Errorf("must be between -%g and %g", limit, limit)
	}
	return nil
}
