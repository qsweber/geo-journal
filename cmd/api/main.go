package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/qsweber/geo-journal/internal/auth"
	"github.com/qsweber/geo-journal/internal/server"
)

// localVerifier accepts any bearer token and treats the caller as LOCAL_USER_ID (default
// "local-user"), so the API can be exercised without signing in to Cognito.
type localVerifier struct{ userID string }

func (v localVerifier) VerifyToken(context.Context, string) (*auth.Claims, error) {
	claims := &auth.Claims{}
	claims.Subject = v.userID
	return claims, nil
}

func main() {
	serviceCtx, err := server.NewServiceContext(context.Background())
	if err != nil {
		log.Fatalf("Failed to initialize service context: %v", err)
	}

	userID := os.Getenv("LOCAL_USER_ID")
	if userID == "" {
		userID = "local-user"
	}
	serviceCtx.CognitoVerifier = localVerifier{userID: userID}
	srv := server.New(serviceCtx)

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "failed to read body", http.StatusBadRequest)
			return
		}

		headers := make(map[string]string, len(r.Header))
		for k, v := range r.Header {
			if len(v) > 0 {
				headers[k] = v[0]
			}
		}
		queryParams := make(map[string]string)
		for k, v := range r.URL.Query() {
			if len(v) > 0 {
				queryParams[k] = v[0]
			}
		}

		resp := srv.Handle(r.Context(), server.Request{
			Method:      r.Method,
			Path:        r.URL.Path,
			Headers:     headers,
			QueryParams: queryParams,
			Body:        string(body),
		})
		for key, value := range resp.Headers {
			w.Header().Set(key, value)
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = w.Write([]byte(resp.Body))
	})

	log.Printf("listening on :8080 as user %q", userID)
	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatalf("api server failed: %v", err)
	}
}
