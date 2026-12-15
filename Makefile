build-lambda::
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o ./bootstrap ./cmd/lambda/main.go
	rm -f ./handler.zip
	zip -j ./handler.zip ./bootstrap

test::
	go test -race ./...
