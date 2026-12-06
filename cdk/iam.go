package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

var assumeRolePolicyDocument = map[string]interface{}{
	"Version": "2012-10-17",
	"Statement": []interface{}{
		map[string]interface{}{
			"Sid":    "",
			"Effect": "Allow",
			"Principal": map[string]interface{}{
				"Service": "lambda.amazonaws.com",
			},
			"Action": "sts:AssumeRole",
		},
	},
}

var logPolicyDocument = map[string]interface{}{
	"Version": "2012-10-17",
	"Statement": []interface{}{
		map[string]interface{}{
			"Effect": "Allow",
			"Action": []interface{}{
				"logs:CreateLogGroup",
				"logs:CreateLogStream",
				"logs:PutLogEvents",
			},
			"Resource": "arn:aws:logs:*:*:*",
		},
	},
}

func dynamoDBPolicyDocument(recordsTable awsdynamodb.CfnTable) map[string]interface{} {
	return map[string]interface{}{
		"Version": "2012-10-17",
		"Statement": []interface{}{
			map[string]interface{}{
				"Effect": "Allow",
				"Action": []interface{}{
					"dynamodb:PutItem",
					"dynamodb:UpdateItem",
					"dynamodb:DeleteItem",
					"dynamodb:Query",
				},
				"Resource": *recordsTable.AttrArn(),
			},
		},
	}
}

// createBaseRole builds the Lambda execution role shared by the API, the Cognito
// post-confirmation trigger and the S3 upload Lambda. CloudFormation has no standalone
// "attached role policy" resource for inline policies - they are just entries in the Role's
// own Policies property - so the inline policies are embedded directly on the CfnRole here.
//
// S3 access: PutObject backs the presigned upload forms the API signs, GetObject the presigned
// download URLs, and DeleteObject lets the S3 upload Lambda remove objects with no record.
func createBaseRole(scope constructs.Construct, projectStackName string, cfg EnvConfig, recordsTable awsdynamodb.CfnTable) awsiam.CfnRole {
	role := awsiam.NewCfnRole(scope, jsii.String("TaskExecRole"), &awsiam.CfnRoleProps{
		RoleName:                 jsii.String(cfg.TaskExecRoleName),
		AssumeRolePolicyDocument: assumeRolePolicyDocument,
		Policies: []interface{}{
			&awsiam.CfnRole_PolicyProperty{
				PolicyName:     jsii.String(projectStackName + "-lambda-log-policy"),
				PolicyDocument: logPolicyDocument,
			},
			&awsiam.CfnRole_PolicyProperty{
				PolicyName:     jsii.String(projectStackName + "-lambda-s3-policy"),
				PolicyDocument: uploadBucketPolicyDocument(cfg, "s3:PutObject", "s3:GetObject", "s3:DeleteObject"),
			},
			&awsiam.CfnRole_PolicyProperty{
				PolicyName:     jsii.String(projectStackName + "-dynamodb-policy"),
				PolicyDocument: dynamoDBPolicyDocument(recordsTable),
			},
		},
	})

	return role
}
