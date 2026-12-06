package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/qsweber/geo-journal/internal/auth"
)

const (
	apiPrefix    = "/api/v0"
	imagesPrefix = apiPrefix + "/images/"
)

type Request struct {
	Method      string
	Path        string
	Headers     map[string]string
	QueryParams map[string]string
	Body        string
}

type Response struct {
	StatusCode int
	Body       string
	Headers    map[string]string
}

type Server interface {
	Handle(ctx context.Context, req Request) Response
	Status() Response
	ListImages(ctx context.Context, req Request) Response
	CreateImage(ctx context.Context, req Request) Response
	DeleteImage(ctx context.Context, req Request, imageID string) Response
}

type ServerImpl struct {
	serviceContext ServiceContext
}

func New(serviceContext ServiceContext) Server {
	return &ServerImpl{
		serviceContext: serviceContext,
	}
}

func (s *ServerImpl) Handle(ctx context.Context, req Request) Response {
	method := strings.ToUpper(req.Method)

	switch req.Path {
	case apiPrefix + "/status":
		if method != "GET" {
			return errorResponse(405, errors.New("method not allowed"))
		}
		return s.Status()
	case apiPrefix + "/images":
		if method != "GET" {
			return errorResponse(405, errors.New("method not allowed"))
		}
		return s.ListImages(ctx, req)
	case apiPrefix + "/presign":
		if method != "POST" {
			return errorResponse(405, errors.New("method not allowed"))
		}
		return s.CreateImage(ctx, req)
	}

	if imageID, ok := strings.CutPrefix(req.Path, imagesPrefix); ok && !strings.Contains(imageID, "/") {
		if method != "DELETE" {
			return errorResponse(405, errors.New("method not allowed"))
		}
		return s.DeleteImage(ctx, req, imageID)
	}

	return errorResponse(404, errors.New("route not found"))
}

// header returns the named request header, matching its name case-insensitively: REST API
// events keep the client's casing, while HTTP/2 clients send lowercase names.
func header(req Request, name string) string {
	for key, value := range req.Headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func (s *ServerImpl) authenticateRequest(ctx context.Context, req Request) (*auth.Claims, error) {
	if s.serviceContext.CognitoVerifier == nil {
		return nil, errors.New("authentication is not configured")
	}
	authHeader := header(req, "Authorization")
	if authHeader == "" {
		return nil, errors.New("authorization header is missing")
	}
	token, err := auth.ExtractBearerToken(authHeader)
	if err != nil {
		return nil, fmt.Errorf("failed to extract bearer token: %w", err)
	}
	claims, err := s.serviceContext.CognitoVerifier.VerifyToken(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("failed to verify token: %w", err)
	}
	if claims.Subject == "" {
		return nil, errors.New("token has no subject")
	}
	return claims, nil
}

// corsHeaders are set on every response. The REST API proxies OPTIONS preflights to the
// Lambda too, which answers them in cmd/apigateway.
func corsHeaders() map[string]string {
	return map[string]string{
		"Access-Control-Allow-Origin": "*",
		"Cache-Control":               "no-store",
	}
}

func jsonResponse(statusCode int, payload any) Response {
	body, err := json.Marshal(payload)
	if err != nil {
		return errorResponse(500, err)
	}
	headers := corsHeaders()
	headers["Content-Type"] = "application/json"
	return Response{StatusCode: statusCode, Body: string(body), Headers: headers}
}

func noContentResponse() Response {
	return Response{StatusCode: 204, Headers: corsHeaders()}
}

func errorResponse(statusCode int, err error) Response {
	body, marshalErr := json.Marshal(map[string]string{"error": err.Error()})
	if marshalErr != nil {
		body = []byte(`{"error":"failed to marshal error response"}`)
	}
	headers := corsHeaders()
	headers["Content-Type"] = "application/json"
	return Response{StatusCode: statusCode, Body: string(body), Headers: headers}
}
