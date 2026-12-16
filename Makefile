build-apigateway-lambda::
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o ./bootstrap ./cmd/apigateway/main.go
	rm -f ./handler.zip
	zip -j ./handler.zip ./bootstrap

build-dynamostream-lambda::
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o ./bootstrap ./cmd/dynamostream/main.go
	rm -f ./stream.zip
	zip -j ./stream.zip ./bootstrap

build-postconfirmation-lambda::
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o ./bootstrap ./cmd/postconfirmation/main.go
	rm -f ./postconfirmation.zip
	zip -j ./postconfirmation.zip ./bootstrap

build-s3upload-lambda::
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags lambda.norpc -o ./bootstrap ./cmd/s3upload/main.go
	rm -f ./s3upload.zip
	zip -j ./s3upload.zip ./bootstrap

build-lambdas:: build-apigateway-lambda build-dynamostream-lambda build-postconfirmation-lambda build-s3upload-lambda

test::
	go test -race ./...

# The Natural Earth release internal/geo/geodata/boundaries.gob.gz is built from. To update the
# boundaries, change it, run `make geodata`, bump geo.Version, and after deploying run
# cmd/backfilllocations (see docs/photo-locations.md).
NATURAL_EARTH_VERSION := v5.1.2
NATURAL_EARTH_URL := https://raw.githubusercontent.com/nvkelso/natural-earth-vector/$(NATURAL_EARTH_VERSION)/geojson

geodata::
	rm -rf ./.geodata && mkdir -p ./.geodata
	for f in ne_10m_admin_0_countries ne_10m_admin_1_states_provinces ne_10m_admin_2_counties; do \
		curl -sSfL -o ./.geodata/$$f.geojson $(NATURAL_EARTH_URL)/$$f.geojson || exit 1; \
	done
	go run ./cmd/geodata -in ./.geodata -source naturalearth-$(NATURAL_EARTH_VERSION)
	rm -rf ./.geodata
