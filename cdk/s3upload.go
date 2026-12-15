package main

import (
	"fmt"

	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3assets"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

type S3UploadResources struct {
	Function   awslambda.CfnFunction
	Permission awslambda.CfnPermission
}

// createS3UploadResources creates the Lambda the upload bucket notifies when an object is
// created. It marks the photo READY, or deletes the object if its photo record is gone. The
// bucket's notification configuration (in createUploadBucketResources) points at it.
func createS3UploadResources(scope constructs.Construct, projectStackName string, cfg EnvConfig, role awsiam.CfnRole, recordsTable awsdynamodb.CfnTable) *S3UploadResources {
	bucketName := uploadBucketName(projectStackName)

	asset := awss3assets.NewAsset(scope, jsii.String("S3UploadFunctionAsset"), &awss3assets.AssetProps{
		Path: jsii.String("../s3upload.zip"),
	})

	function := awslambda.NewCfnFunction(scope, jsii.String("S3UploadFunction"), &awslambda.CfnFunctionProps{
		FunctionName:  jsii.String(projectStackName + "-s3-upload-function"),
		Handler:       jsii.String("bootstrap"),
		Role:          role.AttrArn(),
		LoggingConfig: functionLogging(scope, "S3UploadFunctionLogs", projectStackName, "s3-upload-function"),
		Runtime:       jsii.String("provided.al2023"),
		Code: &awslambda.CfnFunction_CodeProperty{
			S3Bucket: asset.S3BucketName(),
			S3Key:    asset.S3ObjectKey(),
		},
		Environment: &awslambda.CfnFunction_EnvironmentProperty{
			Variables: map[string]*string{
				"RECORDS_TABLE": recordsTable.Ref(),
				"UPLOAD_BUCKET": jsii.String(bucketName),
			},
		},
	})
	function.AddDependency(role)

	// S3 checks that it may invoke the function when the bucket's notification configuration
	// is saved, so the bucket depends on this permission.
	permission := awslambda.NewCfnPermission(scope, jsii.String("S3UploadPermission"), &awslambda.CfnPermissionProps{
		Action:        jsii.String("lambda:InvokeFunction"),
		FunctionName:  function.Ref(),
		Principal:     jsii.String("s3.amazonaws.com"),
		SourceAccount: jsii.String(cfg.Account),
		SourceArn:     jsii.String(fmt.Sprintf("arn:aws:s3:::%s", bucketName)),
	})

	return &S3UploadResources{
		Function:   function,
		Permission: permission,
	}
}
