package main

import (
	"context"
	"encoding/base64"
	"log"
	"log/slog"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/qsweber/geo-journal/internal/server"
)

type apiGatewayHandler func(ctx context.Context, request events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error)

// newHandler adapts REST API proxy events to the server's Request/Response types, and logs
// one JSON line per request.
func newHandler(srv server.Server, logger *slog.Logger) apiGatewayHandler {
	return func(ctx context.Context, request events.APIGatewayProxyRequest) (events.APIGatewayProxyResponse, error) {
		start := time.Now()
		resp := handle(ctx, srv, request)

		// Headers, the body and the query string are left out on purpose: they can carry the
		// bearer token, user input and the caller's location.
		logger.InfoContext(ctx, "request",
			"requestId", request.RequestContext.RequestID,
			"method", request.HTTPMethod,
			"path", request.Path,
			"status", resp.StatusCode,
			"durationMs", time.Since(start).Milliseconds(),
			"sourceIp", request.RequestContext.Identity.SourceIP,
			"userAgent", request.RequestContext.Identity.UserAgent,
		)

		return resp, nil
	}
}

func handle(ctx context.Context, srv server.Server, request events.APIGatewayProxyRequest) events.APIGatewayProxyResponse {
	// The REST API proxies CORS preflights to the Lambda, so answer them here.
	if request.HTTPMethod == "OPTIONS" {
		return events.APIGatewayProxyResponse{
			StatusCode: 200,
			Headers: map[string]string{
				"Access-Control-Allow-Origin":  "*",
				"Access-Control-Allow-Methods": "GET, POST, PUT, DELETE, OPTIONS",
				"Access-Control-Allow-Headers": "Content-Type, Authorization",
				"Cache-Control":                "no-store",
			},
		}
	}

	body := request.Body
	if request.IsBase64Encoded {
		decoded, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			return events.APIGatewayProxyResponse{StatusCode: 400, Body: `{"error":"invalid base64 body"}`}
		}
		body = string(decoded)
	}

	resp := srv.Handle(ctx, server.Request{
		Method:      request.HTTPMethod,
		Path:        request.Path,
		Headers:     request.Headers,
		QueryParams: request.QueryStringParameters,
		Body:        body,
	})

	return events.APIGatewayProxyResponse{
		StatusCode: resp.StatusCode,
		Body:       resp.Body,
		Headers:    resp.Headers,
	}
}

func main() {
	serviceCtx, err := server.NewServiceContext(context.Background())
	if err != nil {
		log.Fatalf("Failed to initialize service context: %v", err)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	lambda.Start(newHandler(server.New(serviceCtx), logger))
}
