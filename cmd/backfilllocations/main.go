// Command backfilllocations sets the location of every ready photo that has none, or one made
// by an older geo.Version. New photos get theirs when they become ready (cmd/s3upload); run
// this once after deploying a change that bumps geo.Version, and once for photos uploaded
// before locations were stored.
//
//	AWS_PROFILE=... AWS_REGION=us-west-2 RECORDS_TABLE=geo-journal-dev-records \
//	  go run ./cmd/backfilllocations -dry-run
//
// It reads the whole records table, and is safe to run again: photos already up to date are
// left alone.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/qsweber/geo-journal/internal/geo"
	"github.com/qsweber/geo-journal/internal/geo/geodata"
	"github.com/qsweber/geo-journal/internal/repositories"
)

// Locator is the part of geo.Locator the backfill uses.
type Locator interface {
	Locate(lat, lng float64) geo.Location
}

type summary struct {
	updated, upToDate, pending, gone, noMatch int
}

// backfill sets the location of every ready photo whose location is missing or out of date.
// With dryRun it only reports what it would set.
func backfill(ctx context.Context, photos repositories.PhotosRepository, locator Locator, dryRun bool, out io.Writer) (summary, error) {
	var s summary
	err := photos.ScanPhotos(ctx, func(page []repositories.Photo) error {
		for _, photo := range page {
			switch {
			case photo.Status != repositories.PhotoStatusReady:
				// Located when it becomes ready.
				s.pending++
				continue
			case photo.Location != nil && photo.Location.Version >= geo.Version:
				s.upToDate++
				continue
			}

			location := locator.Locate(photo.Latitude, photo.Longitude)
			if !dryRun {
				found, err := photos.SetPhotoLocation(ctx, photo.UserID, photo.ID, location)
				if err != nil {
					return fmt.Errorf("set location of %s/%s: %w", photo.UserID, photo.ID, err)
				}
				if !found {
					// Deleted since the scan read it.
					s.gone++
					continue
				}
			}
			s.updated++
			if location.Status == geo.StatusNoMatch {
				s.noMatch++
			}
			fmt.Fprintf(out, "%s/%s (%v, %v): %s %s %s %s\n", photo.UserID, photo.ID, photo.Latitude, photo.Longitude,
				location.Status, location.Country, location.Subdivision, location.County)
		}
		return nil
	})
	return s, err
}

func main() {
	dryRun := flag.Bool("dry-run", false, "report the locations that would be set, without writing them")
	flag.Parse()

	tableName := os.Getenv("RECORDS_TABLE")
	if tableName == "" {
		log.Fatalf("RECORDS_TABLE environment variable is not set")
	}

	ctx := context.Background()
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatalf("Failed to load AWS config: %v", err)
	}
	locator, err := geo.NewLocator(geodata.Boundaries)
	if err != nil {
		log.Fatalf("Failed to load boundary data: %v", err)
	}

	s, err := backfill(ctx, repositories.NewPhotosRepository(tableName, dynamodb.NewFromConfig(cfg)), locator, *dryRun, os.Stdout)
	verb := "updated"
	if *dryRun {
		verb = "would update"
	}
	fmt.Printf("%s %d photos (%d with no match); %d already up to date; %d pending; %d deleted during the run\n",
		verb, s.updated, s.noMatch, s.upToDate, s.pending, s.gone)
	if err != nil {
		log.Fatal(err)
	}
}
