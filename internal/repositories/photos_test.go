package repositories

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func assertPhotoKey(t *testing.T, key map[string]types.AttributeValue, userID, photoID string) {
	t.Helper()
	if got := stringValue(t, key, PartitionKeyAttribute); got != "USER#"+userID {
		t.Errorf("pk = %q, want %q", got, "USER#"+userID)
	}
	if got := stringValue(t, key, SortKeyAttribute); got != "PHOTO#"+photoID {
		t.Errorf("sk = %q, want %q", got, "PHOTO#"+photoID)
	}
}

func photoItem(userID, photoID string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		PartitionKeyAttribute: &types.AttributeValueMemberS{Value: UserPartitionKey(userID)},
		SortKeyAttribute:      &types.AttributeValueMemberS{Value: PhotoSortKey(photoID)},
		"id":                  &types.AttributeValueMemberS{Value: photoID},
		"user_id":             &types.AttributeValueMemberS{Value: userID},
		"name":                &types.AttributeValueMemberS{Value: "sunset.jpg"},
		"latitude":            &types.AttributeValueMemberN{Value: "45.5"},
		"longitude":           &types.AttributeValueMemberN{Value: "-122.6"},
		"taken_at":            &types.AttributeValueMemberN{Value: "1714000000"},
		"s3_key":              &types.AttributeValueMemberS{Value: PhotoS3Key(userID, photoID)},
		"status":              &types.AttributeValueMemberS{Value: "READY"},
		"created_at":          &types.AttributeValueMemberN{Value: "1700000000000"},
	}
}

func TestParsePhotoS3Key(t *testing.T) {
	tests := []struct {
		key             string
		userID, photoID string
		ok              bool
	}{
		{"user-1/photo-1", "user-1", "photo-1", true},
		{"user-1", "", "", false},
		{"/photo-1", "", "", false},
		{"user-1/", "", "", false},
		{"user-1/a/b", "", "", false},
	}
	for _, tt := range tests {
		userID, photoID, ok := ParsePhotoS3Key(tt.key)
		if userID != tt.userID || photoID != tt.photoID || ok != tt.ok {
			t.Errorf("ParsePhotoS3Key(%q) = %q, %q, %v; want %q, %q, %v", tt.key, userID, photoID, ok, tt.userID, tt.photoID, tt.ok)
		}
	}
	if userID, photoID, _ := ParsePhotoS3Key(PhotoS3Key("u", "p")); userID != "u" || photoID != "p" {
		t.Errorf("round trip = %q, %q", userID, photoID)
	}
}

func TestCreatePendingPhoto(t *testing.T) {
	client := &fakeDynamoDB{}
	repo := NewPhotosRepository(testTable, client)
	expiresAt := time.Unix(1800000000, 0)

	photo, err := repo.CreatePendingPhoto(context.Background(), NewPhoto{
		UserID:    "user-1",
		ID:        "photo-1",
		Name:      "sunset.jpg",
		Latitude:  45.5,
		Longitude: -122.6,
		TakenAt:   time.Unix(1714000000, 0),
	}, expiresAt)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	input := client.putInput
	if aws.ToString(input.TableName) != testTable {
		t.Errorf("TableName = %q, want %q", aws.ToString(input.TableName), testTable)
	}
	assertPhotoKey(t, input.Item, "user-1", "photo-1")
	for name, want := range map[string]string{
		"id": "photo-1", "user_id": "user-1", "name": "sunset.jpg", "s3_key": "user-1/photo-1", "status": "PENDING",
	} {
		if got := stringValue(t, input.Item, name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	// Coordinates are numbers, so they can be compared and filtered on.
	if got := numberValue(t, input.Item, "latitude"); got != "45.5" {
		t.Errorf("latitude = %q, want 45.5", got)
	}
	if got := numberValue(t, input.Item, "longitude"); got != "-122.6" {
		t.Errorf("longitude = %q, want -122.6", got)
	}
	if got := numberValue(t, input.Item, "taken_at"); got != "1714000000" {
		t.Errorf("taken_at = %q, want 1714000000", got)
	}
	if got := numberValue(t, input.Item, "ttl"); got != "1800000000" {
		t.Errorf("ttl = %q, want 1800000000", got)
	}
	if got := aws.ToString(input.ConditionExpression); got != "attribute_not_exists(pk)" {
		t.Errorf("ConditionExpression = %q, want attribute_not_exists(pk)", got)
	}
	if photo.S3Key != "user-1/photo-1" || photo.Status != PhotoStatusPending {
		t.Errorf("photo = %+v", photo)
	}
}

func TestCreatePendingPhoto_PropagatesErrors(t *testing.T) {
	wantErr := errors.New("boom")
	repo := NewPhotosRepository(testTable, &fakeDynamoDB{putErr: wantErr})

	if _, err := repo.CreatePendingPhoto(context.Background(), NewPhoto{UserID: "u", ID: "p"}, time.Now()); !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestGetPhoto(t *testing.T) {
	client := &fakeDynamoDB{getOutput: &dynamodb.GetItemOutput{Item: photoItem("user-1", "photo-1")}}
	repo := NewPhotosRepository(testTable, client)

	photo, err := repo.GetPhoto(context.Background(), "user-1", "photo-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertPhotoKey(t, client.getInput.Key, "user-1", "photo-1")
	if aws.ToString(client.getInput.TableName) != testTable {
		t.Errorf("TableName = %q, want %q", aws.ToString(client.getInput.TableName), testTable)
	}
	want := Photo{
		PK: "USER#user-1", SK: "PHOTO#photo-1", ID: "photo-1", UserID: "user-1", Name: "sunset.jpg",
		Latitude: 45.5, Longitude: -122.6, TakenAt: 1714000000, S3Key: "user-1/photo-1",
		Status: PhotoStatusReady, CreatedAt: 1700000000000,
	}
	if photo == nil || *photo != want {
		t.Errorf("photo = %+v, want %+v", photo, want)
	}
}

func TestGetPhoto_NotFound(t *testing.T) {
	repo := NewPhotosRepository(testTable, &fakeDynamoDB{getOutput: &dynamodb.GetItemOutput{}})

	photo, err := repo.GetPhoto(context.Background(), "user-1", "missing")
	if err != nil || photo != nil {
		t.Errorf("GetPhoto = %+v, %v; want nil, nil", photo, err)
	}
}

func TestGetPhoto_PropagatesErrors(t *testing.T) {
	wantErr := errors.New("boom")
	repo := NewPhotosRepository(testTable, &fakeDynamoDB{getErr: wantErr})

	if _, err := repo.GetPhoto(context.Background(), "u", "p"); !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestMarkPhotoReady(t *testing.T) {
	client := &fakeDynamoDB{}
	repo := NewPhotosRepository(testTable, client)

	found, err := repo.MarkPhotoReady(context.Background(), "user-1", "photo-1")
	if err != nil || !found {
		t.Fatalf("MarkPhotoReady = %v, %v; want true, nil", found, err)
	}

	input := client.updateInput
	assertPhotoKey(t, input.Key, "user-1", "photo-1")
	if got := aws.ToString(input.UpdateExpression); got != "SET #status = :ready REMOVE #ttl" {
		t.Errorf("UpdateExpression = %q", got)
	}
	if got := stringValue(t, input.ExpressionAttributeValues, ":ready"); got != "READY" {
		t.Errorf(":ready = %q, want READY", got)
	}
	// Confirming an upload must never create a photo the API didn't.
	if got := aws.ToString(input.ConditionExpression); got != "attribute_exists(pk)" {
		t.Errorf("ConditionExpression = %q, want attribute_exists(pk)", got)
	}
}

func TestMarkPhotoReady_NotFound(t *testing.T) {
	repo := NewPhotosRepository(testTable, &fakeDynamoDB{updateErr: &types.ConditionalCheckFailedException{}})

	found, err := repo.MarkPhotoReady(context.Background(), "user-1", "missing")
	if err != nil || found {
		t.Errorf("MarkPhotoReady = %v, %v; want false, nil", found, err)
	}
}

func TestMarkPhotoReady_PropagatesErrors(t *testing.T) {
	wantErr := errors.New("boom")
	repo := NewPhotosRepository(testTable, &fakeDynamoDB{updateErr: wantErr})

	if _, err := repo.MarkPhotoReady(context.Background(), "u", "p"); !errors.Is(err, wantErr) {
		t.Errorf("error = %v, want %v", err, wantErr)
	}
}

func TestListReadyPhotos_FollowsPages(t *testing.T) {
	lastKey := map[string]types.AttributeValue{"pk": &types.AttributeValueMemberS{Value: "next"}}
	client := &fakeDynamoDB{queryOutputs: []*dynamodb.QueryOutput{
		{Items: []map[string]types.AttributeValue{photoItem("user-1", "photo-1")}, LastEvaluatedKey: lastKey},
		{Items: []map[string]types.AttributeValue{photoItem("user-1", "photo-2")}},
	}}
	repo := NewPhotosRepository(testTable, client)

	photos, err := repo.ListReadyPhotos(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(photos) != 2 || photos[0].ID != "photo-1" || photos[1].ID != "photo-2" {
		t.Fatalf("photos = %+v", photos)
	}
	if photos[0].TakenAt != 1714000000 || photos[0].Status != PhotoStatusReady {
		t.Errorf("photo = %+v", photos[0])
	}

	if len(client.queryInputs) != 2 {
		t.Fatalf("got %d queries, want 2", len(client.queryInputs))
	}
	first := client.queryInputs[0]
	if got := stringValue(t, first.ExpressionAttributeValues, ":pk"); got != "USER#user-1" {
		t.Errorf(":pk = %q", got)
	}
	if got := stringValue(t, first.ExpressionAttributeValues, ":photo"); got != "PHOTO#" {
		t.Errorf(":photo = %q", got)
	}
	if got := stringValue(t, first.ExpressionAttributeValues, ":ready"); got != "READY" {
		t.Errorf(":ready = %q", got)
	}
	if first.ExclusiveStartKey != nil {
		t.Errorf("first query has a start key")
	}
	if got := stringValue(t, client.queryInputs[1].ExclusiveStartKey, "pk"); got != "next" {
		t.Errorf("second query start key = %q, want next", got)
	}
}

func TestListReadyPhotos_EmptyIsNotNil(t *testing.T) {
	repo := NewPhotosRepository(testTable, &fakeDynamoDB{queryOutputs: []*dynamodb.QueryOutput{{}}})

	photos, err := repo.ListReadyPhotos(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if photos == nil || len(photos) != 0 {
		t.Errorf("photos = %#v, want an empty slice", photos)
	}
}

func TestDeletePhoto(t *testing.T) {
	client := &fakeDynamoDB{}
	repo := NewPhotosRepository(testTable, client)

	found, err := repo.DeletePhoto(context.Background(), "user-1", "photo-1")
	if err != nil || !found {
		t.Fatalf("DeletePhoto = %v, %v; want true, nil", found, err)
	}
	assertPhotoKey(t, client.deleteInput.Key, "user-1", "photo-1")
	if got := aws.ToString(client.deleteInput.ConditionExpression); got != "attribute_exists(pk)" {
		t.Errorf("ConditionExpression = %q, want attribute_exists(pk)", got)
	}
}

func TestDeletePhoto_NotFound(t *testing.T) {
	repo := NewPhotosRepository(testTable, &fakeDynamoDB{deleteErr: &types.ConditionalCheckFailedException{}})

	found, err := repo.DeletePhoto(context.Background(), "user-1", "missing")
	if err != nil || found {
		t.Errorf("DeletePhoto = %v, %v; want false, nil", found, err)
	}
}
