package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qsweber/geo-journal/internal/auth"
	"github.com/qsweber/geo-journal/internal/repositories"
)

const testUser = "user-123"

type fakeVerifier struct{ err error }

func (f fakeVerifier) VerifyToken(_ context.Context, token string) (*auth.Claims, error) {
	if f.err != nil {
		return nil, f.err
	}
	claims := &auth.Claims{}
	claims.Subject = testUser
	return claims, nil
}

type fakePhotos struct {
	created   *repositories.NewPhoto
	expiresAt time.Time
	createErr error
	listed    []repositories.Photo
	listErr   error
	deleted   []string
	found     bool
	deleteErr error
}

func (f *fakePhotos) CreatePendingPhoto(_ context.Context, photo repositories.NewPhoto, expiresAt time.Time) (*repositories.Photo, error) {
	f.created = &photo
	f.expiresAt = expiresAt
	if f.createErr != nil {
		return nil, f.createErr
	}
	return &repositories.Photo{ID: photo.ID}, nil
}

func (f *fakePhotos) MarkPhotoReady(context.Context, string, string) (bool, error) {
	return false, errors.New("not used by the API")
}

func (f *fakePhotos) ListReadyPhotos(_ context.Context, userID string) ([]repositories.Photo, error) {
	if userID != testUser {
		return nil, errors.New("wrong user")
	}
	return f.listed, f.listErr
}

func (f *fakePhotos) DeletePhoto(_ context.Context, userID, photoID string) (bool, error) {
	f.deleted = append(f.deleted, userID+"/"+photoID)
	return f.found, f.deleteErr
}

type fakeStorage struct {
	uploadKey string
	uploadErr error
}

func (f *fakeStorage) PresignUpload(_ context.Context, key string, _ time.Duration) (string, map[string]string, error) {
	f.uploadKey = key
	if f.uploadErr != nil {
		return "", nil, f.uploadErr
	}
	return "https://bucket.s3.amazonaws.com", map[string]string{"key": key, "policy": "p"}, nil
}

func (f *fakeStorage) PresignDownload(_ context.Context, key string, _ time.Duration) (string, error) {
	return "https://download/" + key, nil
}

func (f *fakeStorage) DeleteObject(context.Context, string) error {
	return errors.New("the API never deletes objects directly")
}

func newTestServer(photos *fakePhotos, storage *fakeStorage) Server {
	return New(ServiceContext{
		Repositories:    repositories.Repositories{Photos: photos},
		PhotoStorage:    storage,
		CognitoVerifier: fakeVerifier{},
	})
}

var authHeaders = map[string]string{"Authorization": "Bearer token"}

func formRequest(values url.Values) Request {
	return Request{
		Method:  "POST",
		Path:    "/v1/presign",
		Headers: map[string]string{"authorization": "Bearer token", "content-type": "application/x-www-form-urlencoded"},
		Body:    values.Encode(),
	}
}

func validForm() url.Values {
	return url.Values{
		"name":      {"sunset.jpg"},
		"latitude":  {"45.5231"},
		"longitude": {"-122.6765"},
		"taken_at":  {"1714000000"},
	}
}

func decode[T any](t *testing.T, resp Response) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		t.Fatalf("invalid JSON body %q: %v", resp.Body, err)
	}
	return out
}

func TestPing(t *testing.T) {
	resp := newTestServer(&fakePhotos{}, &fakeStorage{}).Handle(context.Background(), Request{Method: "GET", Path: "/v1/ping"})
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if out := decode[pingOutput](t, resp); out.Text != "ok" {
		t.Errorf("text = %q, want ok", out.Text)
	}
}

func TestRouting(t *testing.T) {
	tests := []struct {
		method, path string
		want         int
	}{
		{"POST", "/v1/ping", 405},
		{"POST", "/v1/images", 405},
		{"GET", "/v1/presign", 405},
		{"GET", "/v1/images/" + uuid.NewString(), 405},
		{"DELETE", "/v1/images/a/b", 404},
		{"GET", "/v1/unknown", 404},
	}
	for _, tt := range tests {
		resp := newTestServer(&fakePhotos{}, &fakeStorage{}).Handle(context.Background(), Request{Method: tt.method, Path: tt.path, Headers: authHeaders})
		if resp.StatusCode != tt.want {
			t.Errorf("%s %s = %d, want %d", tt.method, tt.path, resp.StatusCode, tt.want)
		}
	}
}

func TestProtectedRoutesRequireAuth(t *testing.T) {
	srv := New(ServiceContext{
		Repositories:    repositories.Repositories{Photos: &fakePhotos{}},
		PhotoStorage:    &fakeStorage{},
		CognitoVerifier: fakeVerifier{err: errors.New("bad token")},
	})
	for _, req := range []Request{
		{Method: "GET", Path: "/v1/images", Headers: authHeaders},
		formRequest(validForm()),
		{Method: "DELETE", Path: "/v1/images/" + uuid.NewString(), Headers: authHeaders},
		{Method: "GET", Path: "/v1/images"},
	} {
		if resp := srv.Handle(context.Background(), req); resp.StatusCode != 401 {
			t.Errorf("%s %s = %d, want 401", req.Method, req.Path, resp.StatusCode)
		}
	}
}

func TestListImages(t *testing.T) {
	photos := &fakePhotos{listed: []repositories.Photo{
		{ID: "old", Name: "a.jpg", Latitude: "1", Longitude: "2", TakenAt: 100, S3Key: testUser + "/old"},
		{ID: "new", Name: "b.jpg", Latitude: "3", Longitude: "4", TakenAt: 200, S3Key: testUser + "/new"},
	}}
	resp := newTestServer(photos, &fakeStorage{}).Handle(context.Background(), Request{Method: "GET", Path: "/v1/images", Headers: authHeaders})
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}

	out := decode[imagesOutput](t, resp)
	want := []imageOutput{
		{ID: "new", Name: "b.jpg", Latitude: "3", Longitude: "4", TakenAt: "200", PresignedURL: "https://download/" + testUser + "/new"},
		{ID: "old", Name: "a.jpg", Latitude: "1", Longitude: "2", TakenAt: "100", PresignedURL: "https://download/" + testUser + "/old"},
	}
	if len(out.Images) != len(want) {
		t.Fatalf("images = %+v", out.Images)
	}
	for i := range want {
		if out.Images[i] != want[i] {
			t.Errorf("images[%d] = %+v, want %+v", i, out.Images[i], want[i])
		}
	}
}

func TestListImages_EmptyIsArray(t *testing.T) {
	resp := newTestServer(&fakePhotos{listed: []repositories.Photo{}}, &fakeStorage{}).Handle(context.Background(), Request{Method: "GET", Path: "/v1/images", Headers: authHeaders})
	if resp.Body != `{"images":[]}` {
		t.Errorf("body = %s", resp.Body)
	}
}

func TestCreateImage(t *testing.T) {
	photos := &fakePhotos{}
	storage := &fakeStorage{}
	before := time.Now()

	resp := newTestServer(photos, storage).Handle(context.Background(), formRequest(validForm()))
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}

	out := decode[createImageOutput](t, resp)
	if _, err := uuid.Parse(out.ID); err != nil {
		t.Errorf("id %q is not a UUID", out.ID)
	}
	if storage.uploadKey != testUser+"/"+out.ID {
		t.Errorf("upload key = %q, want %q", storage.uploadKey, testUser+"/"+out.ID)
	}
	if out.URL == "" || out.Data["key"] != storage.uploadKey {
		t.Errorf("output = %+v", out)
	}
	for field := range out.Data {
		if strings.HasPrefix(field, "x-amz-meta-") {
			t.Errorf("upload form carries S3 metadata field %q", field)
		}
	}

	want := repositories.NewPhoto{
		UserID: testUser, ID: out.ID, Name: "sunset.jpg", Latitude: "45.5231", Longitude: "-122.6765",
		TakenAt: time.Unix(1714000000, 0).UTC(),
	}
	if photos.created == nil || *photos.created != want {
		t.Errorf("created = %+v, want %+v", photos.created, want)
	}
	if photos.expiresAt.Before(before.Add(pendingPhotoTTL)) || photos.expiresAt.After(time.Now().Add(pendingPhotoTTL)) {
		t.Errorf("expiresAt = %v, want about %v from now", photos.expiresAt, pendingPhotoTTL)
	}
}

func TestCreateImage_InvalidInput(t *testing.T) {
	tests := map[string]func(url.Values){
		"missing name":       func(v url.Values) { v.Del("name") },
		"missing latitude":   func(v url.Values) { v.Del("latitude") },
		"bad latitude":       func(v url.Values) { v.Set("latitude", "north") },
		"latitude too large": func(v url.Values) { v.Set("latitude", "91") },
		"longitude too low":  func(v url.Values) { v.Set("longitude", "-180.5") },
		"bad taken_at":       func(v url.Values) { v.Set("taken_at", "yesterday") },
		"control character":  func(v url.Values) { v.Set("name", "a\nb") },
		"long name":          func(v url.Values) { v.Set("name", strings.Repeat("a", maxNameLength+1)) },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			form := validForm()
			mutate(form)
			photos := &fakePhotos{}
			resp := newTestServer(photos, &fakeStorage{}).Handle(context.Background(), formRequest(form))
			if resp.StatusCode != 400 {
				t.Errorf("status = %d, want 400", resp.StatusCode)
			}
			if photos.created != nil {
				t.Error("a photo was created for invalid input")
			}
		})
	}
}

func TestCreateImage_AcceptsCharsetInContentType(t *testing.T) {
	req := formRequest(validForm())
	req.Headers["content-type"] = "application/x-www-form-urlencoded;charset=UTF-8"
	if resp := newTestServer(&fakePhotos{}, &fakeStorage{}).Handle(context.Background(), req); resp.StatusCode != 200 {
		t.Errorf("status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}
}

func TestResponsesHaveNoCORSHeaders(t *testing.T) {
	resp := newTestServer(&fakePhotos{}, &fakeStorage{}).Handle(context.Background(), Request{Method: "GET", Path: "/v1/ping"})
	if _, ok := resp.Headers["Access-Control-Allow-Origin"]; ok {
		t.Error("response has a CORS header")
	}
	if resp.Headers["Cache-Control"] != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", resp.Headers["Cache-Control"])
	}
}

func TestCreateImage_RequiresFormBody(t *testing.T) {
	req := formRequest(validForm())
	req.Headers["content-type"] = "application/json"
	if resp := newTestServer(&fakePhotos{}, &fakeStorage{}).Handle(context.Background(), req); resp.StatusCode != 400 {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestCreateImage_PresignFailureWritesNothing(t *testing.T) {
	photos := &fakePhotos{}
	resp := newTestServer(photos, &fakeStorage{uploadErr: errors.New("no credentials")}).Handle(context.Background(), formRequest(validForm()))
	if resp.StatusCode != 500 {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
	if photos.created != nil {
		t.Error("a photo record was written although presigning failed")
	}
}

func TestCreateImage_RecordFailure(t *testing.T) {
	resp := newTestServer(&fakePhotos{createErr: errors.New("throttled")}, &fakeStorage{}).Handle(context.Background(), formRequest(validForm()))
	if resp.StatusCode != 500 {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
}

func TestDeleteImage(t *testing.T) {
	id := uuid.NewString()
	photos := &fakePhotos{found: true}
	resp := newTestServer(photos, &fakeStorage{}).Handle(context.Background(), Request{Method: "DELETE", Path: "/v1/images/" + id, Headers: authHeaders})
	if resp.StatusCode != 204 || resp.Body != "" {
		t.Fatalf("response = %d %q, want 204 with no body", resp.StatusCode, resp.Body)
	}
	if _, ok := resp.Headers["Content-Type"]; ok {
		t.Error("204 response has a Content-Type")
	}
	if len(photos.deleted) != 1 || photos.deleted[0] != testUser+"/"+id {
		t.Errorf("deleted = %v", photos.deleted)
	}
}

func TestDeleteImage_NotFound(t *testing.T) {
	photos := &fakePhotos{found: false}
	srv := newTestServer(photos, &fakeStorage{})

	resp := srv.Handle(context.Background(), Request{Method: "DELETE", Path: "/v1/images/" + uuid.NewString(), Headers: authHeaders})
	if resp.StatusCode != 404 {
		t.Errorf("missing photo: status = %d, want 404", resp.StatusCode)
	}

	resp = srv.Handle(context.Background(), Request{Method: "DELETE", Path: "/v1/images/not-a-uuid", Headers: authHeaders})
	if resp.StatusCode != 404 {
		t.Errorf("non-UUID id: status = %d, want 404", resp.StatusCode)
	}
	if len(photos.deleted) != 1 {
		t.Errorf("deleted = %v, want only the UUID lookup", photos.deleted)
	}
}

func TestDeleteImage_Error(t *testing.T) {
	resp := newTestServer(&fakePhotos{deleteErr: errors.New("boom")}, &fakeStorage{}).Handle(context.Background(), Request{Method: "DELETE", Path: "/v1/images/" + uuid.NewString(), Headers: authHeaders})
	if resp.StatusCode != 500 {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
}
