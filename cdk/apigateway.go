package main

import (
	"encoding/json"
	"fmt"

	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3assets"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

// Burst protection for the API. A flood beyond the stage limits gets 429s from API Gateway before
// it reaches (and is billed as) Lambda invocations, and the reserved concurrency caps how many API
// Lambda instances can run at once, so this function can't drain the account-wide concurrency
// pool that every other Lambda in the account and region shares. Raise these if real traffic
// approaches them.
const (
	apiThrottlingRateLimit  = 50  // steady-state requests per second, across all clients
	apiThrottlingBurstLimit = 100 // requests that can arrive at once above the steady rate
	apiReservedConcurrency  = 20  // max concurrent API Lambda instances
)

// accessLogFormat is one JSON object per request, built from API Gateway's $context variables.
// userAgent and sourceIp make bots and scanners easy to spot.
var accessLogFormat = func() string {
	format, err := json.Marshal(map[string]string{
		"requestId":          "$context.requestId",
		"requestTime":        "$context.requestTime",
		"sourceIp":           "$context.identity.sourceIp",
		"userAgent":          "$context.identity.userAgent",
		"domainName":         "$context.domainName",
		"method":             "$context.httpMethod",
		"path":               "$context.path",
		"status":             "$context.status",
		"responseLength":     "$context.responseLength",
		"responseLatency":    "$context.responseLatency",
		"integrationLatency": "$context.integrationLatency",
		"errorMessage":       "$context.error.message",
	})
	if err != nil {
		panic(err)
	}
	return string(format)
}()

type APIGatewayResources struct {
	Function awslambda.CfnFunction
	Api      awsapigatewayv2.CfnApi
	Stage    awsapigatewayv2.CfnStage
}

func createAPIGatewayResources(
	scope constructs.Construct,
	projectStackName string,
	cfg EnvConfig,
	role awsiam.CfnRole,
	s3Resources *S3Resources,
	dynamoResources *DynamoDBResources,
	cognitoResources *CognitoResources,
) *APIGatewayResources {
	asset := awss3assets.NewAsset(scope, jsii.String("APIGatewayFunctionAsset"), &awss3assets.AssetProps{
		Path: jsii.String("../handler.zip"),
	})

	function := awslambda.NewCfnFunction(scope, jsii.String("APIGatewayFunction"), &awslambda.CfnFunctionProps{
		FunctionName: jsii.String(projectStackName + "-apigateway-function"),
		Handler:      jsii.String("bootstrap"),
		Role:         role.AttrArn(),
		Runtime:      jsii.String("provided.al2023"),
		Timeout:      jsii.Number(30),
		Code: &awslambda.CfnFunction_CodeProperty{
			S3Bucket: asset.S3BucketName(),
			S3Key:    asset.S3ObjectKey(),
		},
		Environment: &awslambda.CfnFunction_EnvironmentProperty{
			Variables: map[string]*string{
				"RECORDS_TABLE":        dynamoResources.RecordsTable.Ref(),
				"UPLOAD_BUCKET":        s3Resources.UploadBucket.Ref(),
				"COGNITO_USER_POOL_ID": cognitoResources.UserPool.AttrUserPoolId(),
				"COGNITO_CLIENT_ID":    cognitoResources.UserPoolClient.AttrClientId(),
			},
		},
		ReservedConcurrentExecutions: jsii.Number(apiReservedConcurrency),
		LoggingConfig:                functionLogging(scope, "APIGatewayFunctionLogs", projectStackName, "apigateway-function"),
	})
	function.AddDependency(role)

	// An HTTP API (API Gateway v2). API Gateway rejects paths outside
	// /v1/ before they reach the Lambda; routing within /v1/ happens in the Go handler.
	// It is served at its default execute-api endpoint.
	api := awsapigatewayv2.NewCfnApi(scope, jsii.String("HttpApi"), &awsapigatewayv2.CfnApiProps{
		Name:         jsii.String(projectStackName + "-api"),
		Description:  jsii.String("An HTTP API for the " + projectStackName + " function"),
		ProtocolType: jsii.String("HTTP"),
		// Keep this explicit: CloudFormation doesn't reset an omitted property on an existing API.
		DisableExecuteApiEndpoint: jsii.Bool(false),
	})

	integration := awsapigatewayv2.NewCfnIntegration(scope, jsii.String("HttpApiIntegration"), &awsapigatewayv2.CfnIntegrationProps{
		ApiId:                api.Ref(),
		IntegrationType:      jsii.String("AWS_PROXY"),
		IntegrationUri:       function.AttrArn(),
		PayloadFormatVersion: jsii.String("2.0"),
	})

	// One access log line per request that reaches the stage, including ones answered without
	// invoking the Lambda (throttled 429s, unmatched routes and preflights, for example).
	accessLogGroup := newLogGroup(scope, "HttpApiAccessLogs", "/"+projectStackName+"/api-access")

	// The $default stage is served at the root of the endpoint (no stage name in the path)
	// and redeploys automatically whenever routes or integrations change.
	stage := awsapigatewayv2.NewCfnStage(scope, jsii.String("HttpApiStage"), &awsapigatewayv2.CfnStageProps{
		ApiId:      api.Ref(),
		StageName:  jsii.String("$default"),
		AutoDeploy: jsii.Bool(true),
		AccessLogSettings: &awsapigatewayv2.CfnStage_AccessLogSettingsProperty{
			DestinationArn: accessLogGroup.AttrArn(),
			Format:         jsii.String(accessLogFormat),
		},
		DefaultRouteSettings: &awsapigatewayv2.CfnStage_RouteSettingsProperty{
			ThrottlingRateLimit:  jsii.Number(apiThrottlingRateLimit),
			ThrottlingBurstLimit: jsii.Number(apiThrottlingBurstLimit),
		},
	})

	// Only /v1/... reaches the Lambda. Anything else (scanners probing /.env, /wp-login.php and
	// so on) gets a 404 from API Gateway without an invocation.
	route := awsapigatewayv2.NewCfnRoute(scope, jsii.String("HttpApiV1Route"), &awsapigatewayv2.CfnRouteProps{
		ApiId:    api.Ref(),
		RouteKey: jsii.String("ANY /v1/{proxy+}"),
		Target:   jsii.String(fmt.Sprintf("integrations/%s", *integration.Ref())),
	})
	stage.AddDependency(route)

	awslambda.NewCfnPermission(scope, jsii.String("APIPermission"), &awslambda.CfnPermissionProps{
		Action:       jsii.String("lambda:InvokeFunction"),
		FunctionName: function.Ref(),
		Principal:    jsii.String("apigateway.amazonaws.com"),
		SourceArn: jsii.String(fmt.Sprintf(
			"arn:aws:execute-api:%s:%s:%s/*",
			cfg.Region,
			cfg.Account,
			*api.Ref(),
		)),
	})

	return &APIGatewayResources{
		Function: function,
		Api:      api,
		Stage:    stage,
	}
}
