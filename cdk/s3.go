package main

import (
	"fmt"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

type S3Resources struct {
	UploadBucket awss3.CfnBucket
}

// uploadBucketName is the upload bucket's name. Other resources use it rather than a reference
// to the bucket, because the bucket's notification configuration depends on the S3 upload Lambda
// and its permission, which need the name first.
func uploadBucketName(projectStackName string) string {
	return projectStackName + "-uploads"
}

// createUploadBucketResources creates the bucket that holds photo bytes. It holds no
// metadata: each object's DynamoDB record (pk USER#<sub>, sk PHOTO#<id>) points at it, by
// its key <sub>/<id>. Every created object notifies the S3 upload Lambda.
func createUploadBucketResources(scope constructs.Construct, projectStackName string, cfg EnvConfig, uploadResources *S3UploadResources) *S3Resources {
	bucket := awss3.NewCfnBucket(scope, jsii.String("UploadBucket"), &awss3.CfnBucketProps{
		BucketName: jsii.String(uploadBucketName(projectStackName)),
		PublicAccessBlockConfiguration: &awss3.CfnBucket_PublicAccessBlockConfigurationProperty{
			BlockPublicAcls:       jsii.Bool(true),
			BlockPublicPolicy:     jsii.Bool(true),
			IgnorePublicAcls:      jsii.Bool(true),
			RestrictPublicBuckets: jsii.Bool(true),
		},
		NotificationConfiguration: &awss3.CfnBucket_NotificationConfigurationProperty{
			LambdaConfigurations: []interface{}{
				&awss3.CfnBucket_LambdaConfigurationProperty{
					Event:    jsii.String("s3:ObjectCreated:*"),
					Function: uploadResources.Function.AttrArn(),
				},
			},
		},
		Tags: &[]*awscdk.CfnTag{
			{Key: jsii.String("Project"), Value: jsii.String("geo-journal")},
			{Key: jsii.String("Stack"), Value: jsii.String(cfg.Env)},
		},
	})
	bucket.AddDependency(uploadResources.Permission)

	return &S3Resources{
		UploadBucket: bucket,
	}
}

// uploadBucketPolicyDocument allows the given actions on the upload bucket's objects.
func uploadBucketPolicyDocument(projectStackName string, actions ...string) map[string]interface{} {
	actionList := make([]interface{}, 0, len(actions))
	for _, action := range actions {
		actionList = append(actionList, action)
	}
	return map[string]interface{}{
		"Version": "2012-10-17",
		"Statement": []interface{}{
			map[string]interface{}{
				"Effect":   "Allow",
				"Action":   actionList,
				"Resource": fmt.Sprintf("arn:aws:s3:::%s/*", uploadBucketName(projectStackName)),
			},
		},
	}
}
