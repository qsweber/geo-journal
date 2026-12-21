# Geo Journal API

![CI](https://github.com/qsweber/geo-journal/actions/workflows/production.yml/badge.svg)

The backend for [geo-journal-web](https://github.com/qsweber/geo-journal-web), which serves it at
`https://geojournal.quinnweber.com/api/v1/...` (dev: `https://geojournal-dev.quinnweber.com/api/v1/...`).
See [API.md](./API.md) for the endpoints, [docs/photo-uploads.md](docs/photo-uploads.md) for how
an upload moves through the system, and [docs/photo-locations.md](docs/photo-locations.md) for how
photos are placed in countries, states and counties.

The layout follows [go-template](https://github.com/qsweber/go-template):

- `cmd/apigateway`: the API Lambda (HTTP API, payload format 2.0)
- `cmd/postconfirmation`: the Cognito post-confirmation trigger, which creates each new user's `USER` record
- `cmd/s3upload`: notified by the upload bucket when an object is created; marks the photo `READY` and sets its location
- `cmd/dynamostream`: consumes the records table's stream; deletes the S3 object of every removed photo
- `cmd/api`: a local HTTP server for development
- `cmd/backfilllocations`: sets the location of ready photos that have none or an outdated one; run by hand
- `cmd/geodata`: builds the embedded boundary data from Natural Earth (`make geodata`)
- `internal/server`: routing, authentication and the API handlers
- `internal/repositories`: DynamoDB access for the single `geo-journal-{stage}-records` table
- `internal/clients`: S3 presigning and deletes
- `internal/geo`: finds the country, state or province, and US county of a point, from embedded Natural Earth boundaries
- `cdk`: AWS CDK (Go) infrastructure

## Data model

Everything lives in one DynamoDB table, keyed by `pk` and `sk`:

| Entity | `pk`         | `sk`              | Attributes                                                                                      |
|--------|--------------|-------------------|-------------------------------------------------------------------------------------------------|
| User   | `USER#<sub>` | `USER`            | `id`, `created_at`                                                                              |
| Photo  | `USER#<sub>` | `PHOTO#<photoId>` | `id`, `user_id`, `name`, `latitude`, `longitude`, `taken_at`, `s3_key`, `status`, `created_at`, `ttl`, `location` |

`<sub>` is the user's Cognito `sub`. A photo's bytes live in the upload bucket at
`<sub>/<photoId>`. The S3 object holds no metadata; the photo record is the only source of truth
and points at the object through `s3_key`.

## Prerequisites

1. Go 1.25.8+
2. (Optional, for deployment) Node.js 22+ and AWS credentials

## Run The API Locally

The local server talks to a real DynamoDB table and S3 bucket, so it needs AWS credentials and:

- `RECORDS_TABLE`: the records table name (for example `geo-journal-dev-records`)
- `UPLOAD_BUCKET`: the upload bucket name (for example `geo-journal-dev-uploads`)
- `LOCAL_USER_ID` (optional): the user every request acts as, `local-user` by default

```bash
RECORDS_TABLE=geo-journal-dev-records UPLOAD_BUCKET=geo-journal-dev-uploads go run ./cmd/api
```

The server listens on port 8080. Protected routes still require an `Authorization: Bearer <token>`
header, but any token value is accepted. Photos uploaded locally only become `READY` (and listed)
if the bucket's S3 upload Lambda is deployed, since that is what confirms an upload.

```bash
curl -i http://localhost:8080/v1/ping
```

```bash
curl -i -X POST \
	-H "Authorization: Bearer local" \
	-H "Content-Type: application/json" \
	--data '{"name":"my-photo.jpg","latitude":45.12,"longitude":-122.64,"taken_at":"2024-04-24T22:13:20Z"}' \
	http://localhost:8080/v1/photos
```

```bash
curl -i -H "Authorization: Bearer local" http://localhost:8080/v1/photos
```

## Lambda Auth Behavior

The API Lambda verifies tokens against the Cognito user pool named by these environment
variables, which the stack sets:

- COGNITO_USER_POOL_ID
- COGNITO_CLIENT_ID

The pool's region is the function's own (`AWS_REGION`, set by the Lambda runtime). If any of these
is missing, the function fails to start, so every request errors, including `/v1/ping`.

## Tests

```bash
make test
```

## Build Lambda Artifacts

```bash
make build-lambdas
```

This produces `handler.zip`, `stream.zip`, `postconfirmation.zip` and `s3upload.zip`, which the
CDK app deploys as assets.

## Infrastructure

The `cdk/` directory is a standalone Go module containing a CDK app with two stacks,
`geo-journal-dev` and `geo-journal-prod` (account `120356305272`, `us-west-2`). Each has:

- the API Lambda (`geo-journal-{stage}-apigateway-function`) and the role it shares with the
  post-confirmation and S3 upload Lambdas;
- an API Gateway HTTP API (`$default` stage, auto-deploy). Only `ANY /v1/{proxy+}` reaches the
  Lambda. It has no custom domain: the stack outputs its base URL as `ApiURL`, and
  geo-journal-web's CloudFront distribution sends `/api/*` to it. If the API is ever replaced,
  update `apiHostname` in geo-journal-web's `cdk/config/{dev,prod}.json`;
- the records table (`geo-journal-{stage}-records`, retained if removed from the stack), with a
  TTL on `ttl` and a stream consumed by `geo-journal-{stage}-dynamodb-stream-function`;
- the upload bucket (`geo-journal-{stage}-uploads`), which notifies
  `geo-journal-{stage}-s3-upload-function` of every created object. Its CORS rule lets the site
  (and, for dev, `http://localhost:3000`) POST uploads to it straight from the browser;
- the Cognito user pool and app client geo-journal-web signs in with (retained if removed from the
  stack), with `geo-journal-{stage}-cognito-post-confirmation-function` as its post-confirmation
  trigger. Cognito sends verification email from `geojournal-no-reply@quinnweber.com`
  (dev: `geojournal-dev-no-reply@quinnweber.com`) through the `quinnweber.com` SES identity, which
  is owned by the `dns` stack in [qsweber/infrastructure](https://github.com/qsweber/infrastructure);
- log groups with 30-day retention: `/geo-journal-{stage}/api-access` and one per function under
  `/geo-journal-{stage}/`.

To work with it locally:

```bash
make build-lambdas
cd cdk
npm install
npx cdk diff geo-journal-dev        # or geo-journal-prod
npx cdk deploy geo-journal-dev
```

## CI/CD

`.github/workflows/ci.yml` checks formatting, vets, tests and builds the Lambda zips, synthesizes
both stacks, then deploys and calls `${ApiURL}/ping`.

- Pull requests to `main` deploy `geo-journal-dev`; merges to `main` deploy `geo-journal-prod`.
- Deploys to one environment never overlap: each workflow is in a `deploy-dev` / `deploy-prod`
  concurrency group with `cancel-in-progress: false`.
- Workflows assume the `github-actions-deploy` IAM role via GitHub OIDC (defined in
  [qsweber/infrastructure](https://github.com/qsweber/infrastructure)), so no AWS secrets are
  stored. The deploy job uses the `dev` and `prod` GitHub environments.
