package main

import (
	"encoding/base64"
	"testing"

	"github.com/aws/aws-lambda-go/events"
)

func TestParseFormValues(t *testing.T) {
	body := "latitude=45.12&longitude=-122.64&taken_at=1714000000&name=my-photo.jpg"

	cases := map[string]events.APIGatewayV2HTTPRequest{
		"plain": {
			Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"},
			Body:    body,
		},
		"base64": {
			Headers:         map[string]string{"content-type": "application/x-www-form-urlencoded; charset=UTF-8"},
			Body:            base64.StdEncoding.EncodeToString([]byte(body)),
			IsBase64Encoded: true,
		},
	}

	for name, request := range cases {
		t.Run(name, func(t *testing.T) {
			form := parseFormValues(request)
			if form["latitude"] != "45.12" || form["name"] != "my-photo.jpg" {
				t.Fatalf("unexpected form: %v", form)
			}
		})
	}
}

func TestParseFormValuesIgnoresOtherContentTypes(t *testing.T) {
	form := parseFormValues(events.APIGatewayV2HTTPRequest{
		Headers: map[string]string{"content-type": "application/json"},
		Body:    `{"latitude":"45.12"}`,
	})
	if len(form) != 0 {
		t.Fatalf("expected empty form, got %v", form)
	}
}
