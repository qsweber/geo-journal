package main

import (
	"context"
	"encoding/base64"
	"log"
	"net/url"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/qsweber/geo-journal/internal/auth"
	"github.com/qsweber/geo-journal/internal/rpc"
	"github.com/qsweber/geo-journal/internal/server"
)

// newHandler adapts HTTP API (payload format 2.0) events to the rpc package's Request/Response
// types. Header names arrive lowercased.
func newHandler(cognitoVerifier *auth.CognitoVerifier) func(context.Context, events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	return func(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
		return handle(ctx, cognitoVerifier, request), nil
	}
}

func handle(ctx context.Context, cognitoVerifier *auth.CognitoVerifier, request events.APIGatewayV2HTTPRequest) events.APIGatewayV2HTTPResponse {
	req := rpc.Request{
		Method:      request.RequestContext.HTTP.Method,
		Path:        request.RawPath,
		Headers:     request.Headers,
		QueryParams: request.QueryStringParameters,
		Form:        parseFormValues(request),
	}

	srv := server.New()

	resp := rpc.Handler(ctx, req, srv, cognitoVerifier)

	return events.APIGatewayV2HTTPResponse{
		StatusCode: resp.StatusCode,
		Body:       resp.Body,
		Headers:    resp.Headers,
	}
}

func parseFormValues(request events.APIGatewayV2HTTPRequest) map[string]string {
	form := map[string]string{}

	if !strings.Contains(strings.ToLower(request.Headers["content-type"]), "application/x-www-form-urlencoded") {
		return form
	}

	body := request.Body
	if request.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(request.Body)
		if err != nil {
			return form
		}
		body = string(decoded)
	}

	parsed, err := url.ParseQuery(body)
	if err != nil {
		return form
	}

	for key, value := range parsed {
		if len(value) > 0 {
			form[key] = value[0]
		}
	}

	return form
}

// main fails the function's startup if the Cognito config is missing, so every request
// (/v1/ping included) errors and the deploy's ping check catches it.
func main() {
	config, err := auth.GetCognitoConfig()
	if err != nil {
		log.Fatalf("failed to load Cognito config: %v", err)
	}

	lambda.Start(newHandler(auth.NewCognitoVerifier(config)))
}
