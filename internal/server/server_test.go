package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qsweber/geo-journal/internal/auth"
	"github.com/qsweber/geo-journal/internal/geo"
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
	got       *repositories.Photo
	getErr    error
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
	return &repositories.Photo{
		ID: photo.ID, UserID: photo.UserID, Name: photo.Name, Latitude: photo.Latitude, Longitude: photo.Longitude,
		TakenAt: photo.TakenAt.Unix(), S3Key: repositories.PhotoS3Key(photo.UserID, photo.ID),
		Status: repositories.PhotoStatusPending, CreatedAt: 1700000000000, TTL: expiresAt.Unix(),
	}, nil
}

func (f *fakePhotos) GetPhoto(_ context.Context, userID, photoID string) (*repositories.Photo, error) {
	if userID != testUser {
		return nil, errors.New("wrong user")
	}
	return f.got, f.getErr
}

func (f *fakePhotos) MarkPhotoReady(context.Context, string, string, geo.Location) (bool, error) {
	return false, errors.New("not used by the API")
}

func (f *fakePhotos) SetPhotoLocation(context.Context, string, string, geo.Location) (bool, error) {
	return false, errors.New("not used by the API")
}

func (f *fakePhotos) ScanPhotos(context.Context, func([]repositories.Photo) error) error {
	return errors.New("not used by the API")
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

var authHeaders = map[string]string{"authorization": "Bearer token"}

func request(method, path, body string) Request {
	return Request{Method: method, Path: path, Headers: authHeaders, Body: body}
}

const validBody = `{"name":"sunset.jpg","latitude":45.5231,"longitude":-122.6765,"taken_at":"2024-04-24T22:13:20Z"}`

func decode[T any](t *testing.T, resp Response) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
		t.Fatalf("invalid JSON body %q: %v", resp.Body, err)
	}
	return out
}

func readyPhoto(id string, takenAt int64) repositories.Photo {
	return repositories.Photo{
		ID: id, UserID: testUser, Name: id + ".jpg", Latitude: 45.5, Longitude: -122.6, TakenAt: takenAt,
		S3Key: testUser + "/" + id, Status: repositories.PhotoStatusReady, CreatedAt: 1700000000000,
	}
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
	id := uuid.NewString()
	tests := []struct {
		method, path string
		want         int
		allow        string
	}{
		{"POST", "/v1/ping", 405, "GET"},
		{"PUT", "/v1/photos", 405, "GET, POST"},
		{"POST", "/v1/photos/" + id, 405, "GET, DELETE"},
		{"GET", "/v1/photos/", 404, ""},
		{"GET", "/v1/photos/a/b", 404, ""},
		{"GET", "/v1/images", 404, ""},
		{"POST", "/v1/presign", 404, ""},
		{"GET", "/v1/unknown", 404, ""},
	}
	for _, tt := range tests {
		resp := newTestServer(&fakePhotos{}, &fakeStorage{}).Handle(context.Background(), request(tt.method, tt.path, ""))
		if resp.StatusCode != tt.want {
			t.Errorf("%s %s = %d, want %d", tt.method, tt.path, resp.StatusCode, tt.want)
		}
		if resp.Headers["Allow"] != tt.allow {
			t.Errorf("%s %s Allow = %q, want %q", tt.method, tt.path, resp.Headers["Allow"], tt.allow)
		}
	}
}

func TestProtectedRoutesRequireAuth(t *testing.T) {
	srv := New(ServiceContext{
		Repositories:    repositories.Repositories{Photos: &fakePhotos{}},
		PhotoStorage:    &fakeStorage{},
		CognitoVerifier: fakeVerifier{err: errors.New("bad token")},
	})
	id := uuid.NewString()
	for _, req := range []Request{
		request("GET", "/v1/photos", ""),
		request("POST", "/v1/photos", validBody),
		request("GET", "/v1/photos/"+id, ""),
		request("DELETE", "/v1/photos/"+id, ""),
		{Method: "GET", Path: "/v1/photos"},
	} {
		if resp := srv.Handle(context.Background(), req); resp.StatusCode != 401 {
			t.Errorf("%s %s = %d, want 401", req.Method, req.Path, resp.StatusCode)
		}
	}
}

func TestResponsesHaveNoCORSHeaders(t *testing.T) {
	resp := newTestServer(&fakePhotos{}, &fakeStorage{}).Handle(context.Background(), Request{Method: "GET", Path: "/v1/ping"})
	if _, ok := resp.Headers["Access-Control-Allow-Origin"]; ok {
		t.Error("response has a CORS header")
	}
	if resp.Headers["Cache-Control"] != "no-store" || resp.Headers["Content-Type"] != "application/json" {
		t.Errorf("headers = %v", resp.Headers)
	}
}

func TestListPhotos(t *testing.T) {
	photos := &fakePhotos{listed: []repositories.Photo{readyPhoto("old", 100), readyPhoto("new", 200)}}
	resp := newTestServer(photos, &fakeStorage{}).Handle(context.Background(), request("GET", "/v1/photos", ""))
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}

	out := decode[photosOutput](t, resp)
	want := []photoOutput{
		{ID: "new", Name: "new.jpg", Latitude: 45.5, Longitude: -122.6, TakenAt: "1970-01-01T00:03:20Z", CreatedAt: "2023-11-14T22:13:20Z", Status: "ready", URL: "https://download/" + testUser + "/new"},
		{ID: "old", Name: "old.jpg", Latitude: 45.5, Longitude: -122.6, TakenAt: "1970-01-01T00:01:40Z", CreatedAt: "2023-11-14T22:13:20Z", Status: "ready", URL: "https://download/" + testUser + "/old"},
	}
	if len(out.Photos) != len(want) {
		t.Fatalf("photos = %+v", out.Photos)
	}
	for i := range want {
		if out.Photos[i] != want[i] {
			t.Errorf("photos[%d] = %+v, want %+v", i, out.Photos[i], want[i])
		}
	}
}

func TestListPhotos_EmptyIsArray(t *testing.T) {
	resp := newTestServer(&fakePhotos{listed: []repositories.Photo{}}, &fakeStorage{}).Handle(context.Background(), request("GET", "/v1/photos", ""))
	if resp.Body != `{"photos":[]}` {
		t.Errorf("body = %s", resp.Body)
	}
}

func TestCreatePhoto(t *testing.T) {
	photos := &fakePhotos{}
	storage := &fakeStorage{}
	before := time.Now()

	resp := newTestServer(photos, storage).Handle(context.Background(), request("POST", "/v1/photos", validBody))
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, want 201: %s", resp.StatusCode, resp.Body)
	}

	out := decode[createPhotoOutput](t, resp)
	if _, err := uuid.Parse(out.Photo.ID); err != nil {
		t.Errorf("id %q is not a UUID", out.Photo.ID)
	}
	if resp.Headers["Location"] != "/v1/photos/"+out.Photo.ID {
		t.Errorf("Location = %q", resp.Headers["Location"])
	}
	wantPhoto := photoOutput{
		ID: out.Photo.ID, Name: "sunset.jpg", Latitude: 45.5231, Longitude: -122.6765,
		TakenAt: "2024-04-24T22:13:20Z", CreatedAt: "2023-11-14T22:13:20Z", Status: "pending",
	}
	if out.Photo != wantPhoto {
		t.Errorf("photo = %+v, want %+v", out.Photo, wantPhoto)
	}

	if storage.uploadKey != testUser+"/"+out.Photo.ID {
		t.Errorf("upload key = %q, want %q", storage.uploadKey, testUser+"/"+out.Photo.ID)
	}
	if out.Upload.URL == "" || out.Upload.Fields["key"] != storage.uploadKey || out.Upload.MaxBytes != 50*1024*1024 {
		t.Errorf("upload = %+v", out.Upload)
	}
	for field := range out.Upload.Fields {
		if strings.HasPrefix(field, "x-amz-meta-") {
			t.Errorf("upload form carries S3 metadata field %q", field)
		}
	}
	expiresAt, err := time.Parse(time.RFC3339, out.Upload.ExpiresAt)
	if err != nil || expiresAt.Before(before.Add(uploadURLExpiry).Add(-time.Second)) {
		t.Errorf("expires_at = %q", out.Upload.ExpiresAt)
	}

	want := repositories.NewPhoto{
		UserID: testUser, ID: out.Photo.ID, Name: "sunset.jpg", Latitude: 45.5231, Longitude: -122.6765,
		TakenAt: time.Date(2024, 4, 24, 22, 13, 20, 0, time.UTC),
	}
	if photos.created == nil || *photos.created != want {
		t.Errorf("created = %+v, want %+v", photos.created, want)
	}
	if photos.expiresAt.Before(before.Add(pendingPhotoTTL)) || photos.expiresAt.After(time.Now().Add(pendingPhotoTTL)) {
		t.Errorf("expiresAt = %v, want about %v from now", photos.expiresAt, pendingPhotoTTL)
	}
}

func TestCreatePhoto_ZeroCoordinatesAreValid(t *testing.T) {
	photos := &fakePhotos{}
	body := `{"name":"null island.jpg","latitude":0,"longitude":0,"taken_at":"2024-04-24T22:13:20Z"}`
	resp := newTestServer(photos, &fakeStorage{}).Handle(context.Background(), request("POST", "/v1/photos", body))
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, want 201: %s", resp.StatusCode, resp.Body)
	}
	if photos.created.Latitude != 0 || photos.created.Longitude != 0 {
		t.Errorf("created = %+v", photos.created)
	}
}

func TestCreatePhoto_ConvertsTakenAtToUTC(t *testing.T) {
	photos := &fakePhotos{}
	body := `{"name":"a.jpg","latitude":1,"longitude":2,"taken_at":"2024-04-24T15:13:20-07:00"}`
	resp := newTestServer(photos, &fakeStorage{}).Handle(context.Background(), request("POST", "/v1/photos", body))
	if resp.StatusCode != 201 {
		t.Fatalf("status = %d, want 201: %s", resp.StatusCode, resp.Body)
	}
	if out := decode[createPhotoOutput](t, resp); out.Photo.TakenAt != "2024-04-24T22:13:20Z" {
		t.Errorf("taken_at = %q, want 2024-04-24T22:13:20Z", out.Photo.TakenAt)
	}
}

func TestCreatePhoto_InvalidInput(t *testing.T) {
	tests := map[string]string{
		"not JSON":           `name=a.jpg`,
		"empty body":         ``,
		"unknown field":      `{"name":"a.jpg","latitude":1,"longitude":2,"taken_at":"2024-04-24T22:13:20Z","extra":1}`,
		"missing name":       `{"latitude":1,"longitude":2,"taken_at":"2024-04-24T22:13:20Z"}`,
		"blank name":         `{"name":"  ","latitude":1,"longitude":2,"taken_at":"2024-04-24T22:13:20Z"}`,
		"control character":  `{"name":"a\nb","latitude":1,"longitude":2,"taken_at":"2024-04-24T22:13:20Z"}`,
		"long name":          `{"name":"` + strings.Repeat("a", maxNameLength+1) + `","latitude":1,"longitude":2,"taken_at":"2024-04-24T22:13:20Z"}`,
		"missing latitude":   `{"name":"a.jpg","longitude":2,"taken_at":"2024-04-24T22:13:20Z"}`,
		"string latitude":    `{"name":"a.jpg","latitude":"1","longitude":2,"taken_at":"2024-04-24T22:13:20Z"}`,
		"latitude too large": `{"name":"a.jpg","latitude":91,"longitude":2,"taken_at":"2024-04-24T22:13:20Z"}`,
		"longitude too low":  `{"name":"a.jpg","latitude":1,"longitude":-180.5,"taken_at":"2024-04-24T22:13:20Z"}`,
		"missing taken_at":   `{"name":"a.jpg","latitude":1,"longitude":2}`,
		"unix taken_at":      `{"name":"a.jpg","latitude":1,"longitude":2,"taken_at":"1714000000"}`,
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			photos := &fakePhotos{}
			resp := newTestServer(photos, &fakeStorage{}).Handle(context.Background(), request("POST", "/v1/photos", body))
			if resp.StatusCode != 400 {
				t.Errorf("status = %d, want 400", resp.StatusCode)
			}
			if photos.created != nil {
				t.Error("a photo was created for invalid input")
			}
		})
	}
}

func TestCreatePhoto_PresignFailureWritesNothing(t *testing.T) {
	photos := &fakePhotos{}
	resp := newTestServer(photos, &fakeStorage{uploadErr: errors.New("no credentials")}).Handle(context.Background(), request("POST", "/v1/photos", validBody))
	if resp.StatusCode != 500 {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
	if photos.created != nil {
		t.Error("a photo record was written although presigning failed")
	}
}

func TestCreatePhoto_RecordFailure(t *testing.T) {
	resp := newTestServer(&fakePhotos{createErr: errors.New("throttled")}, &fakeStorage{}).Handle(context.Background(), request("POST", "/v1/photos", validBody))
	if resp.StatusCode != 500 {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
}

func TestGetPhoto_Ready(t *testing.T) {
	id := uuid.NewString()
	photo := readyPhoto(id, 200)
	resp := newTestServer(&fakePhotos{got: &photo}, &fakeStorage{}).Handle(context.Background(), request("GET", "/v1/photos/"+id, ""))
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}
	out := decode[photoOutput](t, resp)
	if out.ID != id || out.Status != "ready" || out.URL != "https://download/"+testUser+"/"+id {
		t.Errorf("photo = %+v", out)
	}
}

func TestGetPhoto_Location(t *testing.T) {
	id := uuid.NewString()
	photo := readyPhoto(id, 200)
	photo.Location = &geo.Location{
		Status: geo.StatusOK, Continent: "NA", Country: "US", CountryName: "United States of America",
		NECountry: "USA", Subdivision: "US-OR", SubdivisionName: "Oregon", NESubdivision: "USA-3525",
		County: "41051", CountyName: "Multnomah", DistanceKm: 0.4,
		Source: "naturalearth-v5.1.2", Version: 1, GeocodedAt: 1700000000,
	}
	resp := newTestServer(&fakePhotos{got: &photo}, &fakeStorage{}).Handle(context.Background(), request("GET", "/v1/photos/"+id, ""))
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}

	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(resp.Body), &body); err != nil {
		t.Fatal(err)
	}
	want := `{"status":"ok","continent":"NA","country":"US","country_name":"United States of America",` +
		`"ne_country":"USA","subdivision":"US-OR","subdivision_name":"Oregon","ne_subdivision":"USA-3525",` +
		`"county":"41051","county_name":"Multnomah","distance_km":0.4}`
	if got := string(body["location"]); got != want {
		t.Errorf("location =\n  %s\nwant\n  %s", got, want)
	}
}

func TestGetPhoto_NoLocationIsOmitted(t *testing.T) {
	id := uuid.NewString()
	photo := readyPhoto(id, 200)
	resp := newTestServer(&fakePhotos{got: &photo}, &fakeStorage{}).Handle(context.Background(), request("GET", "/v1/photos/"+id, ""))
	if strings.Contains(resp.Body, `"location"`) {
		t.Errorf("body %s has a location, want none", resp.Body)
	}
}

func TestGetPhoto_PendingHasNoURL(t *testing.T) {
	id := uuid.NewString()
	photo := readyPhoto(id, 200)
	photo.Status = repositories.PhotoStatusPending
	resp := newTestServer(&fakePhotos{got: &photo}, &fakeStorage{}).Handle(context.Background(), request("GET", "/v1/photos/"+id, ""))
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200: %s", resp.StatusCode, resp.Body)
	}
	if strings.Contains(resp.Body, `"url"`) {
		t.Errorf("pending photo has a url: %s", resp.Body)
	}
	if out := decode[photoOutput](t, resp); out.Status != "pending" {
		t.Errorf("status = %q, want pending", out.Status)
	}
}

func TestGetPhoto_NotFound(t *testing.T) {
	srv := newTestServer(&fakePhotos{}, &fakeStorage{})
	for _, path := range []string{"/v1/photos/" + uuid.NewString(), "/v1/photos/not-a-uuid"} {
		if resp := srv.Handle(context.Background(), request("GET", path, "")); resp.StatusCode != 404 {
			t.Errorf("GET %s = %d, want 404", path, resp.StatusCode)
		}
	}
}

func TestGetPhoto_Error(t *testing.T) {
	resp := newTestServer(&fakePhotos{getErr: errors.New("boom")}, &fakeStorage{}).Handle(context.Background(), request("GET", "/v1/photos/"+uuid.NewString(), ""))
	if resp.StatusCode != 500 {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
}

func TestDeletePhoto(t *testing.T) {
	id := uuid.NewString()
	photos := &fakePhotos{found: true}
	resp := newTestServer(photos, &fakeStorage{}).Handle(context.Background(), request("DELETE", "/v1/photos/"+id, ""))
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

func TestDeletePhoto_NotFound(t *testing.T) {
	photos := &fakePhotos{found: false}
	srv := newTestServer(photos, &fakeStorage{})

	if resp := srv.Handle(context.Background(), request("DELETE", "/v1/photos/"+uuid.NewString(), "")); resp.StatusCode != 404 {
		t.Errorf("missing photo: status = %d, want 404", resp.StatusCode)
	}
	if resp := srv.Handle(context.Background(), request("DELETE", "/v1/photos/not-a-uuid", "")); resp.StatusCode != 404 {
		t.Errorf("non-UUID id: status = %d, want 404", resp.StatusCode)
	}
	if len(photos.deleted) != 1 {
		t.Errorf("deleted = %v, want only the UUID lookup", photos.deleted)
	}
}

func TestDeletePhoto_Error(t *testing.T) {
	resp := newTestServer(&fakePhotos{deleteErr: errors.New("boom")}, &fakeStorage{}).Handle(context.Background(), request("DELETE", "/v1/photos/"+uuid.NewString(), ""))
	if resp.StatusCode != 500 {
		t.Errorf("status = %d, want 500", resp.StatusCode)
	}
}
