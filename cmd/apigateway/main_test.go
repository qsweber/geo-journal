package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/qsweber/geo-journal/internal/server"
)

// recordingServer records the request it is handed and returns a fixed response.
type recordingServer struct {
	server.Server
	got server.Request
}

func (r *recordingServer) Handle(_ context.Context, req server.Request) server.Response {
	r.got = req
	return server.Response{StatusCode: 201, Body: `{"ok":true}`, Headers: map[string]string{"X-Test": "1"}}
}

func TestHandler_ConvertsRequestAndResponse(t *testing.T) {
	srv := &recordingServer{}
	var logs bytes.Buffer
	handler := newHandler(srv, slog.New(slog.NewJSONHandler(&logs, nil)))

	resp, err := handler(context.Background(), events.APIGatewayProxyRequest{
		HTTPMethod:      "POST",
		Path:            "/api/v0/presign",
		Headers:         map[string]string{"Authorization": "Bearer secret-token"},
		Body:            base64.StdEncoding.EncodeToString([]byte("name=a.jpg")),
		IsBase64Encoded: true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if srv.got.Method != "POST" || srv.got.Path != "/api/v0/presign" || srv.got.Body != "name=a.jpg" {
		t.Errorf("server got %+v", srv.got)
	}
	if srv.got.Headers["Authorization"] != "Bearer secret-token" {
		t.Errorf("headers = %v", srv.got.Headers)
	}
	if resp.StatusCode != 201 || resp.Body != `{"ok":true}` || resp.Headers["X-Test"] != "1" {
		t.Errorf("response = %+v", resp)
	}

	var line map[string]any
	if err := json.Unmarshal(logs.Bytes(), &line); err != nil {
		t.Fatalf("log line is not JSON: %q", logs.String())
	}
	if line["path"] != "/api/v0/presign" || line["status"] != float64(201) {
		t.Errorf("log line = %v", line)
	}
	if strings.Contains(logs.String(), "secret-token") || strings.Contains(logs.String(), "a.jpg") {
		t.Errorf("log line leaks the token or body: %s", logs.String())
	}
}

func TestHandler_AnswersPreflight(t *testing.T) {
	srv := &recordingServer{}
	handler := newHandler(srv, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))

	resp, err := handler(context.Background(), events.APIGatewayProxyRequest{HTTPMethod: "OPTIONS", Path: "/api/v0/presign"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.StatusCode != 200 || resp.Headers["Access-Control-Allow-Headers"] == "" {
		t.Errorf("response = %+v", resp)
	}
	if srv.got.Method != "" {
		t.Error("preflight reached the server")
	}
}

func TestHandler_RejectsInvalidBase64(t *testing.T) {
	handler := newHandler(&recordingServer{}, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))

	resp, _ := handler(context.Background(), events.APIGatewayProxyRequest{HTTPMethod: "POST", Body: "%%%", IsBase64Encoded: true})
	if resp.StatusCode != 400 {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}
