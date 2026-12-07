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

var cognitoVerifier *auth.CognitoVerifier

func init() {
	// Initialize Cognito verifier at startup
	config, err := auth.GetCognitoConfig()
	if err != nil {
		log.Printf("Warning: Failed to load Cognito config: %v", err)
		log.Printf("Authentication will be disabled. Set COGNITO_REGION, COGNITO_USER_POOL_ID, and COGNITO_CLIENT_ID to enable.")
		cognitoVerifier = nil
	} else {
		cognitoVerifier = auth.NewCognitoVerifier(config)
		log.Printf("Cognito authentication enabled for region: %s", config.Region)
	}
}

// handler adapts HTTP API (payload format 2.0) events to the rpc package's Request/Response
// types. Header names arrive lowercased.
func handler(ctx context.Context, request events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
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
	}, nil
}

func parseFormValues(request events.APIGatewayV2HTTPRequest) map[string]string {
	form := map[string]string{}

	contentType := request.Headers["content-type"]
	if contentType == "" {
		contentType = request.Headers["Content-Type"]
	}
	if !strings.Contains(strings.ToLower(contentType), "application/x-www-form-urlencoded") {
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

func main() {
	lambda.Start(handler)
}
