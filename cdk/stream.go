package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3assets"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

// createDynamoDBStreamResources creates the stream Lambda, which logs new USER records and
// deletes the S3 object of every removed PHOTO# record.
func createDynamoDBStreamResources(scope constructs.Construct, projectStackName string, recordsTable awsdynamodb.CfnTable) {
	streamPolicyDocument := map[string]interface{}{
		"Version": "2012-10-17",
		"Statement": []interface{}{
			map[string]interface{}{
				"Effect": "Allow",
				"Action": []interface{}{
					"dynamodb:DescribeStream",
					"dynamodb:GetRecords",
					"dynamodb:GetShardIterator",
					"dynamodb:ListShards",
				},
				"Resource": *recordsTable.AttrStreamArn(),
			},
			map[string]interface{}{
				"Effect": "Allow",
				"Action": []interface{}{
					"dynamodb:ListStreams",
				},
				"Resource": "*",
			},
		},
	}

	streamRole := awsiam.NewCfnRole(scope, jsii.String("DynamoDBStreamRole"), &awsiam.CfnRoleProps{
		RoleName:                 jsii.String(projectStackName + "-dynamodb-stream-role"),
		AssumeRolePolicyDocument: assumeRolePolicyDocument,
		Policies: []interface{}{
			&awsiam.CfnRole_PolicyProperty{
				PolicyName:     jsii.String(projectStackName + "-dynamodb-stream-log-policy"),
				PolicyDocument: logPolicyDocument,
			},
			&awsiam.CfnRole_PolicyProperty{
				PolicyName:     jsii.String(projectStackName + "-dynamodb-stream-policy"),
				PolicyDocument: streamPolicyDocument,
			},
			&awsiam.CfnRole_PolicyProperty{
				PolicyName:     jsii.String(projectStackName + "-dynamodb-stream-s3-policy"),
				PolicyDocument: uploadBucketPolicyDocument(projectStackName, "s3:DeleteObject"),
			},
		},
	})

	asset := awss3assets.NewAsset(scope, jsii.String("DynamoDBStreamFunctionAsset"), &awss3assets.AssetProps{
		Path: jsii.String("../stream.zip"),
	})

	streamFunction := awslambda.NewCfnFunction(scope, jsii.String("DynamoDBStreamFunction"), &awslambda.CfnFunctionProps{
		FunctionName:  jsii.String(projectStackName + "-dynamodb-stream-function"),
		Handler:       jsii.String("bootstrap"),
		Role:          streamRole.AttrArn(),
		LoggingConfig: functionLogging(scope, "DynamoDBStreamFunctionLogs", projectStackName, "dynamodb-stream-function"),
		Runtime:       jsii.String("provided.al2023"),
		Code: &awslambda.CfnFunction_CodeProperty{
			S3Bucket: asset.S3BucketName(),
			S3Key:    asset.S3ObjectKey(),
		},
		Environment: &awslambda.CfnFunction_EnvironmentProperty{
			Variables: map[string]*string{
				"UPLOAD_BUCKET": jsii.String(uploadBucketName(projectStackName)),
			},
		},
	})
	streamFunction.AddDependency(streamRole)

	mapping := awslambda.NewCfnEventSourceMapping(scope, jsii.String("DynamoDBStreamRecordsMapping"), &awslambda.CfnEventSourceMappingProps{
		EventSourceArn:   recordsTable.AttrStreamArn(),
		FunctionName:     streamFunction.Ref(),
		StartingPosition: jsii.String("LATEST"),
		BatchSize:        jsii.Number(1),
		Enabled:          jsii.Bool(true),
		// A failed S3 delete is retried, but a record that keeps failing must not block the
		// shard forever. Records that exhaust their retries are dropped (and logged by Lambda).
		MaximumRetryAttempts: jsii.Number(10),
		// Only invoke the function for newly inserted USER records and removed PHOTO# records
		// (deleted by the API, or expired by TTL).
		FilterCriteria: &awslambda.CfnEventSourceMapping_FilterCriteriaProperty{
			Filters: []interface{}{
				&awslambda.CfnEventSourceMapping_FilterProperty{
					Pattern: jsii.String(`{"eventName":["INSERT"],"dynamodb":{"NewImage":{"sk":{"S":["USER"]}}}}`),
				},
				&awslambda.CfnEventSourceMapping_FilterProperty{
					Pattern: jsii.String(`{"eventName":["REMOVE"],"dynamodb":{"OldImage":{"sk":{"S":[{"prefix":"PHOTO#"}]}}}}`),
				},
			},
		},
	})
	mapping.AddDependency(streamFunction)
}
