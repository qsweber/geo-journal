package server

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

var errImageNotFound = errors.New("image not found")

// DeleteImage deletes the caller's photo record. The S3 object is deleted asynchronously by
// the stream Lambda when it sees the record's REMOVE, so the record stays the only source of
// truth and a failed S3 delete can be retried without the API caring.
func (s *ServerImpl) DeleteImage(ctx context.Context, req Request, imageID string) Response {
	claims, err := s.authenticateRequest(ctx, req)
	if err != nil {
		return errorResponse(401, err)
	}

	// Photo ids are UUIDs; anything else can't name one of the caller's photos.
	if _, err := uuid.Parse(imageID); err != nil {
		return errorResponse(404, errImageNotFound)
	}

	found, err := s.serviceContext.Repositories.Photos.DeletePhoto(ctx, claims.Subject, imageID)
	if err != nil {
		return errorResponse(500, err)
	}
	if !found {
		return errorResponse(404, errImageNotFound)
	}

	return noContentResponse()
}
