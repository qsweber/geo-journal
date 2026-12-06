# Geo Journal API

This repository follows the layout of [go-template](https://github.com/qsweber/go-template):

- `cmd/apigateway`: the API Lambda (REST API proxy events)
- `cmd/postconfirmation`: the Cognito post-confirmation trigger, which creates each new user's `USER` record
- `cmd/s3upload`: notified by the upload bucket when an object is created; marks the photo `READY`
- `cmd/dynamostream`: consumes the records table's stream; deletes the S3 object of every removed photo
- `cmd/api`: a local HTTP server for development
- `internal/server`: routing, authentication and the API handlers
- `internal/repositories`: DynamoDB access for the single `<stack>-records` table
- `internal/clients`: S3 presigning and deletes
- `cdk`: AWS CDK (Go) infrastructure

See [API.md](API.md) for the endpoints and [docs/photo-uploads.md](docs/photo-uploads.md) for how
an upload moves through the system.

## Data model

Everything lives in one DynamoDB table, keyed by `pk` and `sk`:

| Entity | `pk`         | `sk`              | Attributes                                                                                      |
|--------|--------------|-------------------|-------------------------------------------------------------------------------------------------|
| User   | `USER#<sub>` | `USER`            | `id`, `created_at`                                                                              |
| Photo  | `USER#<sub>` | `PHOTO#<photoId>` | `id`, `user_id`, `name`, `latitude`, `longitude`, `taken_at`, `s3_key`, `status`, `created_at`, `ttl` |

`<sub>` is the user's Cognito `sub`. A photo's bytes live in the upload bucket at
`<sub>/<photoId>`. The S3 object holds no metadata; the photo record is the only source of truth
and points at the object through `s3_key`.

## Prerequisites

1. Go 1.24+
2. (Optional, for deployment) Node.js 20+, the AWS CDK CLI, and AWS credentials

## Tests

```bash
make test
```

## Run The API Locally

The local server talks to a real DynamoDB table and S3 bucket, so it needs AWS credentials and:

- `RECORDS_TABLE`: the records table name (for example `geo-journal-dev-records`)
- `UPLOAD_BUCKET`: the upload bucket name (for example `geo-journal-dev-uploads`)
- `LOCAL_USER_ID` (optional): the user every request acts as, `local-user` by default

```bash
RECORDS_TABLE=geo-journal-dev-records UPLOAD_BUCKET=geo-journal-dev-uploads go run ./cmd/api
```

The server listens on port 8080. Protected routes still require an `Authorization: Bearer <token>`
header, but any token value is accepted.

Photos uploaded locally only become `READY` (and listed) if the bucket's S3 upload Lambda is
deployed, since that is what confirms an upload.

```bash
curl -i http://localhost:8080/api/v0/status
```

```bash
curl -i -X POST \
	-H "Authorization: Bearer local" \
	-H "Content-Type: application/x-www-form-urlencoded" \
	--data "latitude=45.12&longitude=-122.64&taken_at=1714000000&name=my-photo.jpg" \
	http://localhost:8080/api/v0/presign
```

```bash
curl -i -H "Authorization: Bearer local" http://localhost:8080/api/v0/images
```

## Lambda Auth Behavior

The API Lambda verifies Cognito ID tokens when these environment variables are set:

- COGNITO_REGION
- COGNITO_USER_POOL_ID
- COGNITO_CLIENT_ID

If configuration is missing, authentication is disabled and protected routes answer `401`.

## Build Lambda Artifacts

```bash
make build-lambdas
```

This produces `handler.zip`, `stream.zip`, `postconfirmation.zip` and `s3upload.zip`, which the
CDK app packages.

## Deploy With CDK

The `cdk/` directory is a standalone Go module containing a CDK app that defines two stacks,
`geo-journal-dev` and `geo-journal-prod`, each targeting `us-west-2`. It also owns the Cognito
user pool/client and SES domain identity used for authentication - the paired
[geo-journal-web](https://github.com/qsweber/geo-journal-web) frontend just consumes the
resulting pool ID/client ID as config.

1. Install the pinned CDK CLI (only needed once):

```bash
cd cdk && npm install
```

2. One-time per AWS account/region, bootstrap the CDK toolkit:

```bash
npx cdk bootstrap aws://<account-id>/us-west-2
```

3. Build the Lambda artifacts (from the repo root) so the CDK app has something to package:

```bash
make build-lambdas
```

4. Review and deploy a stack:

```bash
cd cdk
npx cdk diff geo-journal-dev        # or geo-journal-prod
npx cdk deploy geo-journal-dev
```

5. Tear down when done:

```bash
npx cdk destroy geo-journal-dev
```

Note: the Cognito user pool/client, SES domain identity/Route53 records and the records table are
deployed with a `RETAIN` removal policy, so `cdk destroy` will leave them in place.
