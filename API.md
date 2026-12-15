# Geo Journal API

All endpoints are under `/v1`. The API is served at its default execute-api endpoint (the stack's
`ApiURL` output), and browsers reach it through geo-journal-web's CloudFront distribution at
`https://{site}/api/v1/...` (`geojournal.quinnweber.com` in prod, `geojournal-dev.quinnweber.com`
in dev), which strips the `/api` prefix. It has no CORS configuration, so browsers must call it on
the site's own origin. Paths outside `/v1/` get a 404 from API Gateway.

JSON responses have the following headers:

```
Content-Type: application/json
Cache-Control: no-store
```

---

## Authentication

Protected endpoints require a Cognito ID token in the `Authorization` header:

```
Authorization: Bearer <cognito-id-token>
```

The token is obtained from Cognito after the user signs in. The API validates the token's signature, issuer, audience, and expiry on every request.

---

## Endpoints

| Method   | Path              | Description                                      |
|----------|-------------------|--------------------------------------------------|
| `GET`    | `/v1/ping`        | Health check                                     |
| `GET`    | `/v1/photos`      | List your ready photos                           |
| `POST`   | `/v1/photos`      | Create a photo and get a form to upload its file |
| `GET`    | `/v1/photos/{id}` | Get one photo, ready or not                      |
| `DELETE` | `/v1/photos/{id}` | Delete a photo                                   |

Every `/v1/photos` route requires authentication and only ever sees the caller's own photos.

---

### The photo object

```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "name": "sunset.jpg",
  "latitude": 45.5231,
  "longitude": -122.6765,
  "taken_at": "2024-04-24T22:13:20Z",
  "created_at": "2024-04-25T08:00:00Z",
  "status": "ready",
  "url": "https://geo-journal-prod-uploads.s3.us-west-2.amazonaws.com/..."
}
```

| Field        | Type   | Description                                                                 |
|--------------|--------|-----------------------------------------------------------------------------|
| `id`         | string | Photo UUID                                                                  |
| `name`       | string | Original filename                                                           |
| `latitude`   | number | Decimal degrees, -90 to 90                                                  |
| `longitude`  | number | Decimal degrees, -180 to 180                                                |
| `taken_at`   | string | When the photo was taken, RFC 3339 in UTC                                   |
| `created_at` | string | When the photo was created through the API, RFC 3339 in UTC                 |
| `status`     | string | `pending` until the photo's file has been uploaded, then `ready`            |
| `url`        | string | Ready photos only: a presigned URL to download the file, valid for 1 hour   |

---

### `GET /v1/ping`

Health check. No authentication required.

**Response `200`**

```json
{
  "text": "ok",
  "timestamp": "2026-01-01T00:00:00Z"
}
```

---

### `GET /v1/photos`

Lists the caller's ready photos, most recently taken first. Pending photos (created but not yet
uploaded) are left out.

**Response `200`**

```json
{
  "photos": [ { "id": "...", "status": "ready", "url": "https://...", "...": "..." } ]
}
```

`photos` is an empty array `[]` if the caller has none.

---

### `POST /v1/photos`

Creates a pending photo and returns a presigned form for uploading its file directly to S3. The
photo becomes `ready` once the file has landed, usually within a second or two of the upload
finishing. The S3 object holds only the file; all metadata is stored with the photo.

**Request body (`application/json`)**

```json
{
  "name": "sunset.jpg",
  "latitude": 45.5231,
  "longitude": -122.6765,
  "taken_at": "2024-04-24T15:13:20-07:00"
}
```

| Field       | Required | Description                                                         |
|-------------|----------|---------------------------------------------------------------------|
| `name`      | Yes      | Filename, at most 255 characters, no control characters             |
| `latitude`  | Yes      | Number between -90 and 90 (`0` is valid)                            |
| `longitude` | Yes      | Number between -180 and 180 (`0` is valid)                          |
| `taken_at`  | Yes      | RFC 3339 timestamp, with any offset; it is returned in UTC          |

Unknown fields are rejected.

**Response `201`**, with a `Location: /v1/photos/{id}` header:

```json
{
  "photo": { "id": "550e8400-...", "status": "pending", "...": "..." },
  "upload": {
    "url": "https://geo-journal-prod-uploads.s3.us-west-2.amazonaws.com/",
    "fields": {
      "key": "<user-id>/<photo-id>",
      "policy": "<base64-encoded-policy>",
      "x-amz-algorithm": "AWS4-HMAC-SHA256",
      "x-amz-credential": "...",
      "x-amz-date": "...",
      "x-amz-signature": "...",
      "x-amz-security-token": "..."
    },
    "max_bytes": 52428800,
    "expires_at": "2024-04-25T09:00:00Z"
  }
}
```

To upload the file, `POST` a `multipart/form-data` body to `upload.url` with every entry of
`upload.fields` as a form field and the file as the `file` field, last. The upload must start
before `upload.expires_at` and the file can be at most `upload.max_bytes`.

```js
const res = await fetch("/api/v1/photos", {
  method: "POST",
  headers: { Authorization: `Bearer ${idToken}`, "Content-Type": "application/json" },
  body: JSON.stringify({ name: file.name, latitude, longitude, taken_at: takenAt.toISOString() }),
});
const { photo, upload } = await res.json();

const form = new FormData();
for (const [key, value] of Object.entries(upload.fields)) {
  form.append(key, value);
}
form.append("file", file); // must be last
await fetch(upload.url, { method: "POST", body: form });

// Then poll GET /api/v1/photos/{photo.id} until photo.status is "ready".
```

A photo whose file is never uploaded stays `pending` and is deleted automatically after about a day.

**Response `400`**: the body isn't valid JSON, or a field is missing or invalid.

---

### `GET /v1/photos/{id}`

Returns one of the caller's photos, pending or ready. Poll it after uploading to find out when
the photo is ready.

**Response `200`**: the photo object.

**Response `404`**: no such photo (or it belongs to someone else).

---

### `DELETE /v1/photos/{id}`

Deletes one of the caller's photos. It disappears from the API immediately; its file is deleted
from S3 shortly after.

**Response `204`**: deleted. No response body.

**Response `404`**: no such photo (or it belongs to someone else).

---

## Error Responses

Error responses have a JSON body, `{"error": "<message>"}`, and one of these status codes:

| Status | Meaning                                                              |
|--------|----------------------------------------------------------------------|
| `400`  | Bad request: invalid JSON, or a field is missing or invalid          |
| `401`  | Unauthorized: missing or invalid auth token                          |
| `404`  | Not found: unknown path, or no such photo                            |
| `405`  | Method not allowed; the `Allow` header lists the methods that are    |
| `500`  | Internal server error                                                |
