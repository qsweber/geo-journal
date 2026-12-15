# Geo Journal API

![CI](https://github.com/qsweber/geo-journal/actions/workflows/production.yml/badge.svg)

The backend for [geo-journal-web](https://github.com/qsweber/geo-journal-web), which serves it at
`https://geojournal.quinnweber.com/api/v1/...` (dev: `https://geojournal-dev.quinnweber.com/api/v1/...`).
See [API.md](./API.md) for the endpoints.

This repository contains:

- A local HTTP API entrypoint at cmd/api/main.go
- An AWS Lambda entrypoint at cmd/lambda/main.go
- Shared business logic in internal/server
- Shared request routing in internal/rpc
- AWS CDK (Go) infrastructure code in cdk

## Prerequisites

1. Go 1.25.8+
2. (Optional, for deployment) Node.js 22+ and AWS credentials

## Run The API Locally

Start the local API server from the repository root:

```bash
go run ./cmd/api/main.go
```

The server listens on port 8080.

### Endpoints

1. Health check:

```bash
curl -i http://localhost:8080/v1/ping
```

2. List images without auth (expected 401):

```bash
curl -i http://localhost:8080/v1/images
```

3. List images with JWT auth (expected 200 with a valid token):

```bash
curl -i -H "Authorization: Bearer <jwt-token>" http://localhost:8080/v1/images
```

4. Create an upload presign form:

```bash
curl -i -X POST \
	-H "Authorization: Bearer <jwt-token>" \
	-H "Content-Type: application/x-www-form-urlencoded" \
	--data "latitude=45.12&longitude=-122.64&taken_at=1714000000&name=my-photo.jpg" \
	http://localhost:8080/v1/presign
```

Expected body for a successful ping:

```json
{"text":"ok","timestamp":"2026-01-01T00:00:00Z"}
```

## Local Auth Behavior

For local development, cmd/api/main.go uses a mock token verifier.

- Protected routes still require an Authorization header in Bearer format.
- The token value is not validated against Cognito in local mode.

## S3 Behavior

- Upload presign responses include form-style `url` and `data` fields to preserve old client behavior.
- Images are listed from the per-user S3 prefix and returned with string `latitude`, `longitude`, and `taken_at` fields.
- The upload bucket is `geo-journal-{dev,prod}-uploads`, passed to the Lambda as `GEO_JOURNAL_UPLOAD_BUCKET`.

## Lambda Auth Behavior

The Lambda entrypoint verifies tokens against the Cognito user pool named by these environment
variables, which the stack sets:

- COGNITO_USER_POOL_ID
- COGNITO_CLIENT_ID

The pool's region is the function's own (`AWS_REGION`, set by the Lambda runtime). If any of these
is missing, the function fails to start, so every request errors, including `/v1/ping`.

## Tests

```bash
make test
```

## Build Lambda Artifact

```bash
make build-lambda
```

This produces `bootstrap` and `handler.zip`, which the CDK app deploys as an asset.

## Infrastructure

The `cdk/` directory is a standalone Go module containing a CDK app with two stacks,
`geo-journal-dev` and `geo-journal-prod` (account `120356305272`, `us-west-2`). Each has:

- the Lambda function (`geo-journal-{stage}-apigateway-function`) and its role;
- an API Gateway HTTP API (`$default` stage, auto-deploy). Only `ANY /v1/{proxy+}` reaches the
  Lambda. It has no custom domain: the stack outputs its base URL as `ApiURL`, and
  geo-journal-web's CloudFront distribution sends `/api/*` to it. If the API is ever replaced,
  update `apiHostname` in geo-journal-web's `cdk/config/{dev,prod}.json`;
- the upload bucket (`geo-journal-{stage}-uploads`);
- the Cognito user pool and app client geo-journal-web signs in with (retained if removed from the
  stack). Cognito sends verification email from `geojournal-no-reply@quinnweber.com`
  (dev: `geojournal-dev-no-reply@quinnweber.com`) through the `quinnweber.com` SES identity, which
  is owned by the `dns` stack in [qsweber/infrastructure](https://github.com/qsweber/infrastructure);
- log groups with 30-day retention, `/geo-journal-{stage}/apigateway-function` and
  `/geo-journal-{stage}/api-access`.

To work with it locally:

```bash
make build-lambda
cd cdk
npm install
npx cdk diff geo-journal-dev        # or geo-journal-prod
npx cdk deploy geo-journal-dev
```

## CI/CD

`.github/workflows/ci.yml` checks formatting, vets, tests and builds the Lambda zip, synthesizes
both stacks, then deploys and calls `${ApiURL}/ping`.

- Pull requests to `main` deploy `geo-journal-dev`; merges to `main` deploy `geo-journal-prod`.
- Deploys to one environment never overlap: each workflow is in a `deploy-dev` / `deploy-prod`
  concurrency group with `cancel-in-progress: false`.
- Workflows assume the `github-actions-deploy` IAM role via GitHub OIDC (defined in
  [qsweber/infrastructure](https://github.com/qsweber/infrastructure)), so no AWS secrets are
  stored. The deploy job uses the `dev` and `prod` GitHub environments.
