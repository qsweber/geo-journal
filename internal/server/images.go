package server

import (
	"context"
	"sort"
	"strconv"
	"time"
)

// downloadURLExpiry is how long the presigned image URLs returned by ListImages stay valid.
const downloadURLExpiry = time.Hour

type imageOutput struct {
	ID           string `json:"id"`
	Latitude     string `json:"latitude"`
	Longitude    string `json:"longitude"`
	TakenAt      string `json:"taken_at"`
	Name         string `json:"name"`
	PresignedURL string `json:"presigned_url"`
}

type imagesOutput struct {
	Images []imageOutput `json:"images"`
}

// ListImages returns the caller's uploaded images, newest first. The metadata comes from
// DynamoDB; S3 is only touched to sign each image's download URL (no request is made to it).
func (s *ServerImpl) ListImages(ctx context.Context, req Request) Response {
	claims, err := s.authenticateRequest(ctx, req)
	if err != nil {
		return errorResponse(401, err)
	}

	photos, err := s.serviceContext.Repositories.Photos.ListReadyPhotos(ctx, claims.Subject)
	if err != nil {
		return errorResponse(500, err)
	}
	sort.SliceStable(photos, func(i, j int) bool { return photos[i].TakenAt > photos[j].TakenAt })

	output := imagesOutput{Images: make([]imageOutput, 0, len(photos))}
	for _, photo := range photos {
		url, err := s.serviceContext.PhotoStorage.PresignDownload(ctx, photo.S3Key, downloadURLExpiry)
		if err != nil {
			return errorResponse(500, err)
		}
		output.Images = append(output.Images, imageOutput{
			ID:           photo.ID,
			Latitude:     photo.Latitude,
			Longitude:    photo.Longitude,
			TakenAt:      strconv.FormatInt(photo.TakenAt, 10),
			Name:         photo.Name,
			PresignedURL: url,
		})
	}

	return jsonResponse(200, output)
}
