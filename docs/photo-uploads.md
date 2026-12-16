# Photo uploads

A photo is two things: a record in the DynamoDB records table holding all of its metadata, and an
object in the upload bucket holding only its bytes. The record is the source of truth: a photo
exists if and only if its record does, and the record points at the object through `s3_key`.

Keeping a record and an object in step without a transaction across the two stores comes down to
two rules:

1. **The record is written first.** The API signs the upload form and then writes a `PENDING`
   record with a TTL. Nothing can reach S3 until a record exists for it.
2. **Objects are only deleted in reaction to records going away.** Every way a record can go away
   (the user deletes it, or its TTL expires) emits a `REMOVE` on the table's stream, and the stream
   Lambda deletes the object. An object that lands after its record is gone is deleted by the S3
   upload Lambda.

## Components

| Component | Defined in | Role |
| --- | --- | --- |
| API Lambda | `cmd/apigateway`, `internal/server` | Signs upload forms, writes `PENDING` records, reads and lists records, deletes records. |
| Records table | `cdk/dynamo.go`, `internal/repositories` | Photo records at `pk = USER#<sub>`, `sk = PHOTO#<id>`. TTL on `ttl`; its stream carries new and old images. |
| Upload bucket | `cdk/s3.go`, `internal/clients` | Photo bytes at `<sub>/<id>`. Notifies the S3 upload Lambda of every created object. |
| S3 upload Lambda | `cmd/s3upload`, `cdk/s3upload.go` | Looks up where the photo was taken and marks it `READY` with that location, clearing its TTL, or deletes the object if the record is gone. See [photo-locations.md](photo-locations.md). |
| Stream Lambda | `cmd/dynamostream`, `cdk/stream.go` | Filtered to `REMOVE` of `PHOTO#` records (and `INSERT` of `USER` records). Deletes the removed photo's object. |

## Uploading

```mermaid
sequenceDiagram
    autonumber
    participant B as Browser
    participant API as API Lambda
    participant D as Records table
    participant S3 as Upload bucket
    participant U as S3 upload Lambda

    B->>API: POST /v1/photos {name, latitude, longitude, taken_at}
    API->>API: Sign a POST form for <sub>/<id> (local signing, no network call)
    API->>D: PutItem PHOTO#<id>: metadata, status PENDING, ttl = now + 24h
    API-->>B: 201 {photo (pending), upload {url, fields}}
    B->>S3: POST the form and the file
    S3-->>B: 204
    Note over S3,U: Asynchronous
    S3->>U: ObjectCreated <sub>/<id>
    U->>D: GetItem PHOTO#<id>
    alt Record exists
        U->>U: Look up the location of its latitude and longitude (local, no network call)
        U->>D: UpdateItem SET status = READY, location REMOVE ttl, if the record exists
        D-->>U: OK: the photo is now listed
    else Record is gone (expired or deleted), at either step
        U->>S3: DeleteObject <sub>/<id>
    end
    Note over B,API: Meanwhile the browser polls until the photo is ready
    loop Until status is ready
        B->>API: GET /v1/photos/<id>
        API-->>B: {status: pending | ready, url once ready}
    end
```

## Deleting

```mermaid
sequenceDiagram
    autonumber
    participant B as Browser
    participant API as API Lambda
    participant D as Records table
    participant SL as Stream Lambda
    participant S3 as Upload bucket

    B->>API: DELETE /v1/photos/<id>
    API->>D: DeleteItem PHOTO#<id>, if it exists
    API-->>B: 204 (or 404 if there was no record)
    Note over D,SL: Asynchronous
    D->>SL: Stream REMOVE with the old image
    SL->>S3: DeleteObject s3_key
```

## Failure cases

| What fails | What happens |
| --- | --- |
| Signing the form | The request fails before any record is written. |
| Writing the `PENDING` record | The request fails. The signed form is never returned, so nothing can be uploaded. |
| The browser never uploads | The `PENDING` record is never listed. DynamoDB deletes it after its TTL, and the stream Lambda's delete finds no object. |
| The upload lands but the S3 upload Lambda fails | Lambda retries the event twice. If it keeps failing, the record stays `PENDING` until its TTL expires, and the stream Lambda then deletes the object. |
| The upload lands after the record expired or was deleted | The S3 upload Lambda finds no record and deletes the object. |
| The stream Lambda's S3 delete fails | It returns an error and the stream retries the record, up to 10 times. Deleting a missing object succeeds, so retries are safe. |

DynamoDB usually deletes expired items within a few days of their TTL, not at the exact time. A
`PENDING` record that has expired but not yet been deleted can still be confirmed by a late upload,
which clears its TTL.
