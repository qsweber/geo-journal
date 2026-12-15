package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/qsweber/geo-journal/internal/auth"
)

// Every route is under /v1. API Gateway only forwards /v1/... to the Lambda, and browsers reach
// it through geo-journal-web's CloudFront distribution at /api/v1/..., which strips /api.
const (
	apiPrefix    = "/v1"
	photosPath   = apiPrefix + "/photos"
	photosPrefix = photosPath + "/"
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
	Ping() Response
	ListPhotos(ctx context.Context, req Request) Response
	CreatePhoto(ctx context.Context, req Request) Response
	GetPhoto(ctx context.Context, req Request, photoID string) Response
	DeletePhoto(ctx context.Context, req Request, photoID string) Response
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
	case apiPrefix + "/ping":
		if method != "GET" {
			return methodNotAllowed("GET")
		}
		return s.Ping()
	case photosPath:
		switch method {
		case "GET":
			return s.ListPhotos(ctx, req)
		case "POST":
			return s.CreatePhoto(ctx, req)
		default:
			return methodNotAllowed("GET, POST")
		}
	}

	if photoID, ok := strings.CutPrefix(req.Path, photosPrefix); ok && photoID != "" && !strings.Contains(photoID, "/") {
		switch method {
		case "GET":
			return s.GetPhoto(ctx, req, photoID)
		case "DELETE":
			return s.DeletePhoto(ctx, req, photoID)
		default:
			return methodNotAllowed("GET, DELETE")
		}
	}

	return errorResponse(404, errors.New("route not found"))
}

func methodNotAllowed(allowed string) Response {
	resp := errorResponse(405, errors.New("method not allowed"))
	resp.Headers["Allow"] = allowed
	return resp
}

// header returns the named request header, matching its name case-insensitively. HTTP API
// events lowercase header names; the local server keeps the client's casing.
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

// baseHeaders are set on every response. There are no CORS headers: browsers call the API on the
// site's own origin, through geo-journal-web's CloudFront distribution.
func baseHeaders() map[string]string {
	return map[string]string{
		"Cache-Control": "no-store",
	}
}

func jsonResponse(statusCode int, payload any) Response {
	body, err := json.Marshal(payload)
	if err != nil {
		return errorResponse(500, err)
	}
	headers := baseHeaders()
	headers["Content-Type"] = "application/json"
	return Response{StatusCode: statusCode, Body: string(body), Headers: headers}
}

func noContentResponse() Response {
	return Response{StatusCode: 204, Headers: baseHeaders()}
}

func errorResponse(statusCode int, err error) Response {
	body, marshalErr := json.Marshal(map[string]string{"error": err.Error()})
	if marshalErr != nil {
		body = []byte(`{"error":"failed to marshal error response"}`)
	}
	headers := baseHeaders()
	headers["Content-Type"] = "application/json"
	return Response{StatusCode: statusCode, Body: string(body), Headers: headers}
}
