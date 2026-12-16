package repositories

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
)

// The app uses a single-table DynamoDB design: every entity lives in the one
// "<stack>-records" table, distinguished by its partition key (pk) and sort key (sk).
//
//	pk = USER#<sub>   sk = USER              the user, written by the Cognito post-confirmation trigger
//	pk = USER#<sub>   sk = PHOTO#<photoId>   a photo's metadata and a pointer to its S3 object
const (
	PartitionKeyAttribute = "pk"
	SortKeyAttribute      = "sk"
	// TTLAttribute is the table's time-to-live attribute (epoch seconds). DynamoDB deletes an
	// item some time after it passes, which emits a REMOVE record on the table's stream.
	TTLAttribute = "ttl"
)

// DynamoDBAPI is the subset of the DynamoDB client the repositories use, so tests can
// substitute a fake. *dynamodb.Client satisfies it.
type DynamoDBAPI interface {
	PutItem(ctx context.Context, params *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	UpdateItem(ctx context.Context, params *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	DeleteItem(ctx context.Context, params *dynamodb.DeleteItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	Query(ctx context.Context, params *dynamodb.QueryInput, optFns ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	Scan(ctx context.Context, params *dynamodb.ScanInput, optFns ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error)
}

type Repositories struct {
	Users  UsersRepository
	Photos PhotosRepository
}
