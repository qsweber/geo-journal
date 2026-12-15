package main

import (
	"fmt"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

func NewGeoJournalStack(scope constructs.Construct, id string, cfg EnvConfig, props *awscdk.StackProps) awscdk.Stack {
	stack := awscdk.NewStack(scope, jsii.String(id), props)

	projectStackName := "geo-journal-" + cfg.Env

	dynamoResources := createDynamoDBResources(stack, projectStackName)

	role := createBaseRole(stack, projectStackName, dynamoResources.RecordsTable)

	createDynamoDBStreamResources(stack, projectStackName, dynamoResources.RecordsTable)

	s3UploadResources := createS3UploadResources(stack, projectStackName, cfg, role, dynamoResources.RecordsTable)

	s3Resources := createUploadBucketResources(stack, projectStackName, cfg, s3UploadResources)

	postConfirmationFunction := createPostConfirmationFunction(stack, projectStackName, role, dynamoResources.RecordsTable)

	cognitoResources := createCognitoResources(stack, projectStackName, cfg, postConfirmationFunction)

	apigatewayResources := createAPIGatewayResources(stack, projectStackName, cfg, role, s3Resources, dynamoResources, cognitoResources)

	// The API is served only at its default execute-api endpoint. The front end
	// (qsweber/geo-journal-web) proxies /api/* to it through its CloudFront distribution; its
	// config holds this endpoint's hostname, so update it there if the API is ever replaced.
	apiHostname := fmt.Sprintf("%s.execute-api.%s.amazonaws.com", *apigatewayResources.Api.Ref(), cfg.Region)

	awscdk.NewCfnOutput(stack, jsii.String("LambdaName"), &awscdk.CfnOutputProps{
		Value: apigatewayResources.Function.FunctionName(),
	})
	awscdk.NewCfnOutput(stack, jsii.String("RecordsTableName"), &awscdk.CfnOutputProps{
		Value: dynamoResources.RecordsTable.Ref(),
	})
	awscdk.NewCfnOutput(stack, jsii.String("UploadBucketOutput"), &awscdk.CfnOutputProps{
		Value: s3Resources.UploadBucket.Ref(),
	})
	awscdk.NewCfnOutput(stack, jsii.String("CognitoUserPoolId"), &awscdk.CfnOutputProps{
		Value: cognitoResources.UserPool.AttrUserPoolId(),
	})
	awscdk.NewCfnOutput(stack, jsii.String("CognitoUserPoolClientId"), &awscdk.CfnOutputProps{
		Value: cognitoResources.UserPoolClient.AttrClientId(),
	})
	awscdk.NewCfnOutput(stack, jsii.String("ApiURL"), &awscdk.CfnOutputProps{
		Value: jsii.String(fmt.Sprintf("https://%s/v1", apiHostname)),
	})

	return stack
}
