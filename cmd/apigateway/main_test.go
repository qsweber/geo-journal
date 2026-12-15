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

func httpRequest(method, path string) events.APIGatewayV2HTTPRequest {
	return events.APIGatewayV2HTTPRequest{
		RawPath: path,
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			RequestID: "req-1",
			HTTP:      events.APIGatewayV2HTTPRequestContextHTTPDescription{Method: method, SourceIP: "203.0.113.1"},
		},
	}
}

func TestHandler_ConvertsRequestAndResponse(t *testing.T) {
	srv := &recordingServer{}
	var logs bytes.Buffer
	handler := newHandler(srv, slog.New(slog.NewJSONHandler(&logs, nil)))

	request := httpRequest("POST", "/v1/presign")
	request.Headers = map[string]string{"authorization": "Bearer secret-token"}
	request.Body = base64.StdEncoding.EncodeToString([]byte("name=a.jpg"))
	request.IsBase64Encoded = true

	resp, err := handler(context.Background(), request)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if srv.got.Method != "POST" || srv.got.Path != "/v1/presign" || srv.got.Body != "name=a.jpg" {
		t.Errorf("server got %+v", srv.got)
	}
	if srv.got.Headers["authorization"] != "Bearer secret-token" {
		t.Errorf("headers = %v", srv.got.Headers)
	}
	if resp.StatusCode != 201 || resp.Body != `{"ok":true}` || resp.Headers["X-Test"] != "1" {
		t.Errorf("response = %+v", resp)
	}

	var line map[string]any
	if err := json.Unmarshal(logs.Bytes(), &line); err != nil {
		t.Fatalf("log line is not JSON: %q", logs.String())
	}
	if line["path"] != "/v1/presign" || line["status"] != float64(201) || line["requestId"] != "req-1" {
		t.Errorf("log line = %v", line)
	}
	if strings.Contains(logs.String(), "secret-token") || strings.Contains(logs.String(), "a.jpg") {
		t.Errorf("log line leaks the token or body: %s", logs.String())
	}
}

func TestHandler_RejectsInvalidBase64(t *testing.T) {
	srv := &recordingServer{}
	handler := newHandler(srv, slog.New(slog.NewJSONHandler(&bytes.Buffer{}, nil)))

	request := httpRequest("POST", "/v1/presign")
	request.Body = "%%%"
	request.IsBase64Encoded = true

	resp, _ := handler(context.Background(), request)
	if resp.StatusCode != 400 {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
	if srv.got.Method != "" {
		t.Error("an undecodable request reached the server")
	}
}
