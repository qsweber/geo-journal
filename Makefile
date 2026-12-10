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
