package server

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/qsweber/geo-journal/internal/geo"
	"github.com/qsweber/geo-journal/internal/repositories"
)

// downloadURLExpiry is how long the presigned download URL on a ready photo stays valid.
const downloadURLExpiry = time.Hour

var errPhotoNotFound = errors.New("photo not found")

// photoOutput is the public representation of a photo.
type photoOutput struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	TakenAt   string  `json:"taken_at"`
	CreatedAt string  `json:"created_at"`
	// Status is "pending" until the photo's file has landed in S3, then "ready".
	Status string `json:"status"`
	// URL is a presigned download URL, set only on ready photos.
	URL string `json:"url,omitempty"`
	// Location is where the photo was taken, set once it is ready.
	Location *locationOutput `json:"location,omitempty"`
}

// locationOutput is the public representation of a photo's location; see geo.Location.
type locationOutput struct {
	Status          string  `json:"status"`
	Continent       string  `json:"continent,omitempty"`
	Country         string  `json:"country,omitempty"`
	CountryName     string  `json:"country_name,omitempty"`
	NECountry       string  `json:"ne_country,omitempty"`
	Subdivision     string  `json:"subdivision,omitempty"`
	SubdivisionName string  `json:"subdivision_name,omitempty"`
	NESubdivision   string  `json:"ne_subdivision,omitempty"`
	County          string  `json:"county,omitempty"`
	CountyName      string  `json:"county_name,omitempty"`
	DistanceKm      float64 `json:"distance_km"`
}

func newLocationOutput(location *geo.Location) *locationOutput {
	if location == nil {
		return nil
	}
	return &locationOutput{
		Status:          string(location.Status),
		Continent:       location.Continent,
		Country:         location.Country,
		CountryName:     location.CountryName,
		NECountry:       location.NECountry,
		Subdivision:     location.Subdivision,
		SubdivisionName: location.SubdivisionName,
		NESubdivision:   location.NESubdivision,
		County:          location.County,
		CountyName:      location.CountyName,
		DistanceKm:      location.DistanceKm,
	}
}

type photosOutput struct {
	Photos []photoOutput `json:"photos"`
}

// newPhotoOutput converts a photo record. Ready photos get a download URL; signing it is local,
// so no request is made to S3.
func (s *ServerImpl) newPhotoOutput(ctx context.Context, photo repositories.Photo) (photoOutput, error) {
	output := photoOutput{
		ID:        photo.ID,
		Name:      photo.Name,
		Latitude:  photo.Latitude,
		Longitude: photo.Longitude,
		TakenAt:   time.Unix(photo.TakenAt, 0).UTC().Format(time.RFC3339),
		CreatedAt: time.UnixMilli(photo.CreatedAt).UTC().Format(time.RFC3339),
		Status:    strings.ToLower(string(photo.Status)),
		Location:  newLocationOutput(photo.Location),
	}
	if photo.Status == repositories.PhotoStatusReady {
		url, err := s.serviceContext.PhotoStorage.PresignDownload(ctx, photo.S3Key, downloadURLExpiry)
		if err != nil {
			return photoOutput{}, err
		}
		output.URL = url
	}
	return output, nil
}

// ListPhotos returns the caller's ready photos, most recently taken first. Photos whose upload
// hasn't landed yet are left out; GetPhoto returns them.
func (s *ServerImpl) ListPhotos(ctx context.Context, req Request) Response {
	claims, err := s.authenticateRequest(ctx, req)
	if err != nil {
		return errorResponse(401, err)
	}

	photos, err := s.serviceContext.Repositories.Photos.ListReadyPhotos(ctx, claims.Subject)
	if err != nil {
		return errorResponse(500, err)
	}
	sort.SliceStable(photos, func(i, j int) bool { return photos[i].TakenAt > photos[j].TakenAt })

	output := photosOutput{Photos: make([]photoOutput, 0, len(photos))}
	for _, photo := range photos {
		photoOut, err := s.newPhotoOutput(ctx, photo)
		if err != nil {
			return errorResponse(500, err)
		}
		output.Photos = append(output.Photos, photoOut)
	}

	return jsonResponse(200, output)
}

// GetPhoto returns one of the caller's photos, whatever its status, so a client can poll a new
// photo until it is ready.
func (s *ServerImpl) GetPhoto(ctx context.Context, req Request, photoID string) Response {
	claims, err := s.authenticateRequest(ctx, req)
	if err != nil {
		return errorResponse(401, err)
	}
	// Photo ids are UUIDs; anything else can't name one of the caller's photos.
	if _, err := uuid.Parse(photoID); err != nil {
		return errorResponse(404, errPhotoNotFound)
	}

	photo, err := s.serviceContext.Repositories.Photos.GetPhoto(ctx, claims.Subject, photoID)
	if err != nil {
		return errorResponse(500, err)
	}
	if photo == nil {
		return errorResponse(404, errPhotoNotFound)
	}

	output, err := s.newPhotoOutput(ctx, *photo)
	if err != nil {
		return errorResponse(500, err)
	}
	return jsonResponse(200, output)
}

// DeletePhoto deletes the caller's photo record. The S3 object is deleted asynchronously by the
// stream Lambda when it sees the record's REMOVE, so the record stays the only source of truth
// and a failed S3 delete can be retried without the API caring.
func (s *ServerImpl) DeletePhoto(ctx context.Context, req Request, photoID string) Response {
	claims, err := s.authenticateRequest(ctx, req)
	if err != nil {
		return errorResponse(401, err)
	}
	if _, err := uuid.Parse(photoID); err != nil {
		return errorResponse(404, errPhotoNotFound)
	}

	found, err := s.serviceContext.Repositories.Photos.DeletePhoto(ctx, claims.Subject, photoID)
	if err != nil {
		return errorResponse(500, err)
	}
	if !found {
		return errorResponse(404, errPhotoNotFound)
	}

	return noContentResponse()
}
