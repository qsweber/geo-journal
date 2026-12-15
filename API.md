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

### `GET /v1/images`

Returns the authenticated user's uploaded images, newest `taken_at` first. Only images whose
upload has been confirmed are listed: an image created with `POST /v1/presign` appears once
its file has landed in S3, usually within a second or two of the upload finishing.

**Headers**

| Header          | Required | Description          |
|-----------------|----------|----------------------|
| `Authorization` | Yes      | `Bearer <id-token>`  |

**Response `200`**

```json
{
  "images": [
    {
      "id": "550e8400-e29b-41d4-a716-446655440000",
      "name": "sunset.jpg",
      "latitude": "45.5231",
      "longitude": "-122.6765",
      "taken_at": "1714000000",
      "presigned_url": "https://..."
    }
  ]
}
```

| Field           | Type   | Description                                               |
|-----------------|--------|-----------------------------------------------------------|
| `id`            | string | Image UUID                                                |
| `name`          | string | Original filename                                         |
| `latitude`      | string | Decimal latitude string, as it was submitted              |
| `longitude`     | string | Decimal longitude string, as it was submitted             |
| `taken_at`      | string | Unix timestamp (seconds) of when the photo was taken      |
| `presigned_url` | string | Temporary S3 URL to fetch the image (expires in 1 hour)   |

`images` is an empty array `[]` if the user has no uploads.

**Response `401`** — missing or invalid token.

---

### `POST /v1/presign`

Records a new image's metadata and returns a presigned S3 POST form that lets the client upload
the image's file directly to S3. The S3 object holds only the file; every piece of metadata is
stored with the image's record.

**Headers**

| Header          | Required | Description                               |
|-----------------|----------|-------------------------------------------|
| `Authorization` | Yes      | `Bearer <id-token>`                       |
| `Content-Type`  | Yes      | `application/x-www-form-urlencoded`       |

**Request body (form-encoded)**

| Field       | Required | Description                                                   |
|-------------|----------|---------------------------------------------------------------|
| `name`      | Yes      | Filename, e.g. `photo.jpg` (at most 255 characters)           |
| `latitude`  | Yes      | Decimal latitude between -90 and 90, e.g. `45.5231`           |
| `longitude` | Yes      | Decimal longitude between -180 and 180, e.g. `-122.676`       |
| `taken_at`  | Yes      | Unix timestamp (seconds) as a string                          |

**Response `200`**

```json
{
  "id": "550e8400-e29b-41d4-a716-446655440000",
  "url": "https://geo-journal-prod-uploads.s3.us-west-2.amazonaws.com",
  "data": {
    "key": "<user-id>/<image-id>",
    "policy": "<base64-encoded-policy>",
    "x-amz-algorithm": "AWS4-HMAC-SHA256",
    "x-amz-credential": "...",
    "x-amz-date": "...",
    "x-amz-signature": "...",
    "x-amz-security-token": "..."
  }
}
```

To upload the file, submit a `multipart/form-data` POST directly to `url`, including all fields from `data` as form fields, with the file attached as the `file` field last:

```js
const form = new FormData();
for (const [key, value] of Object.entries(data)) {
  form.append(key, value);
}
form.append("file", file); // must be last

await fetch(url, { method: "POST", body: form });
```

The presigned form expires in **1 hour**, and accepts files of up to **50 MB**. If the file is
never uploaded, the image is never listed and its record is removed automatically.

**Response `400`** — a required field is missing or invalid, or the body isn't form-encoded.

**Response `401`** — missing or invalid token.

---

### `DELETE /v1/images/{imageID}`

Deletes an image uploaded by the authenticated user. The image disappears from
`GET /v1/images` immediately; its S3 file is deleted asynchronously shortly after.

**Headers**

| Header          | Required | Description          |
|-----------------|----------|----------------------|
| `Authorization` | Yes      | `Bearer <id-token>`  |

**Path Parameters**

| Parameter | Description                                                      |
|-----------|------------------------------------------------------------------|
| `imageID` | UUID of the image to delete (the `id` field in GET /images)     |

**Response `204`** — Image deleted. No response body.

**Response `401`** — Missing or invalid token.

**Response `404`** — Image not found or does not belong to the user.

**Response `500`** — Server error during deletion.

---

## Error Responses

Error responses have a JSON body, `{"error": "<message>"}`, and one of these status codes:

| Status | Meaning                                         |
|--------|-------------------------------------------------|
| `400`  | Bad request — required fields missing or invalid |
| `401`  | Unauthorized — missing or invalid auth token    |
| `404`  | Not found — unknown path or image               |
| `405`  | Method not allowed                              |
| `500`  | Internal server error                           |
