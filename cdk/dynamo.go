package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

type DynamoDBResources struct {
	RecordsTable awsdynamodb.CfnTable
}

// createDynamoDBResources creates the app's single table. Every entity type lives in it,
// keyed by a generic partition key (pk, e.g. "USER#<id>") and sort key (sk, e.g. "USER" or
// "PHOTO#<id>").
//
// The stream carries old images too, so the stream Lambda can find the S3 object of a photo
// record that was deleted or expired (through the "ttl" attribute).
func createDynamoDBResources(scope constructs.Construct, projectStackName string) *DynamoDBResources {
	recordsTable := awsdynamodb.NewCfnTable(scope, jsii.String("RecordsTable"), &awsdynamodb.CfnTableProps{
		TableName:   jsii.String(projectStackName + "-records"),
		BillingMode: jsii.String("PAY_PER_REQUEST"),
		KeySchema: []interface{}{
			&awsdynamodb.CfnTable_KeySchemaProperty{
				AttributeName: jsii.String("pk"),
				KeyType:       jsii.String("HASH"),
			},
			&awsdynamodb.CfnTable_KeySchemaProperty{
				AttributeName: jsii.String("sk"),
				KeyType:       jsii.String("RANGE"),
			},
		},
		AttributeDefinitions: []interface{}{
			&awsdynamodb.CfnTable_AttributeDefinitionProperty{
				AttributeName: jsii.String("pk"),
				AttributeType: jsii.String("S"),
			},
			&awsdynamodb.CfnTable_AttributeDefinitionProperty{
				AttributeName: jsii.String("sk"),
				AttributeType: jsii.String("S"),
			},
		},
		StreamSpecification: &awsdynamodb.CfnTable_StreamSpecificationProperty{
			StreamViewType: jsii.String("NEW_AND_OLD_IMAGES"),
		},
		TimeToLiveSpecification: &awsdynamodb.CfnTable_TimeToLiveSpecificationProperty{
			AttributeName: jsii.String("ttl"),
			Enabled:       jsii.Bool(true),
		},
		PointInTimeRecoverySpecification: &awsdynamodb.CfnTable_PointInTimeRecoverySpecificationProperty{
			PointInTimeRecoveryEnabled: jsii.Bool(true),
		},
	})
	// The table is the only record of each photo's metadata, so keep it if the stack goes.
	recordsTable.ApplyRemovalPolicy(awscdk.RemovalPolicy_RETAIN, nil)

	return &DynamoDBResources{
		RecordsTable: recordsTable,
	}
}
