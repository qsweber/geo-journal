package repositories

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func assertUserKey(t *testing.T, key map[string]types.AttributeValue, id string) {
	t.Helper()
	if got := stringValue(t, key, PartitionKeyAttribute); got != "USER#"+id {
		t.Errorf("pk = %q, want %q", got, "USER#"+id)
	}
	if got := stringValue(t, key, SortKeyAttribute); got != UserSortKey {
		t.Errorf("sk = %q, want %q", got, UserSortKey)
	}
}

func TestUserPartitionKey(t *testing.T) {
	if got := UserPartitionKey("abc"); got != "USER#abc" {
		t.Errorf("UserPartitionKey = %q, want %q", got, "USER#abc")
	}
}

func TestCreateUser(t *testing.T) {
	client := &fakeDynamoDB{}
	repo := NewUsersRepository(testTable, client)

	if err := repo.CreateUser(context.Background(), "user-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	input := client.putInput
	if aws.ToString(input.TableName) != testTable {
		t.Errorf("TableName = %q, want %q", aws.ToString(input.TableName), testTable)
	}
	assertUserKey(t, input.Item, "user-1")
	if got := stringValue(t, input.Item, "id"); got != "user-1" {
		t.Errorf("id = %q, want %q", got, "user-1")
	}
	if _, ok := input.Item["created_at"].(*types.AttributeValueMemberN); !ok {
		t.Errorf("created_at is %T, want a number", input.Item["created_at"])
	}
	if got := aws.ToString(input.ConditionExpression); got != "attribute_not_exists(pk)" {
		t.Errorf("ConditionExpression = %q, want attribute_not_exists(pk)", got)
	}
}

func TestCreateUser_AlreadyExistsIsNotAnError(t *testing.T) {
	client := &fakeDynamoDB{putErr: &types.ConditionalCheckFailedException{}}
	repo := NewUsersRepository(testTable, client)

	if err := repo.CreateUser(context.Background(), "user-1"); err != nil {
		t.Errorf("expected nil error for an existing user, got %v", err)
	}
}

func TestCreateUser_PropagatesErrors(t *testing.T) {
	wantErr := errors.New("boom")
	repo := NewUsersRepository(testTable, &fakeDynamoDB{putErr: wantErr})

	if err := repo.CreateUser(context.Background(), "user-1"); !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}
