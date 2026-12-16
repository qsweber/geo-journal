package repositories

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/qsweber/geo-journal/internal/geo"
)

const PhotoSortKeyPrefix = "PHOTO#"

type PhotoStatus string

const (
	// PhotoStatusPending marks a photo whose upload URL has been handed out but whose object
	// hasn't landed in S3 yet. Pending photos carry a TTL, so abandoned uploads expire.
	PhotoStatusPending PhotoStatus = "PENDING"
	// PhotoStatusReady marks a photo whose object is in S3. Only ready photos are listed.
	PhotoStatusReady PhotoStatus = "READY"
)

// Photo is the source of truth for a photo: all of its metadata lives here, and S3 only holds
// the bytes, at S3Key.
type Photo struct {
	PK        string      `dynamodbav:"pk"`
	SK        string      `dynamodbav:"sk"`
	ID        string      `dynamodbav:"id"`
	UserID    string      `dynamodbav:"user_id"`
	Name      string      `dynamodbav:"name"`
	Latitude  float64     `dynamodbav:"latitude"`
	Longitude float64     `dynamodbav:"longitude"`
	TakenAt   int64       `dynamodbav:"taken_at"`
	S3Key     string      `dynamodbav:"s3_key"`
	Status    PhotoStatus `dynamodbav:"status"`
	CreatedAt int64       `dynamodbav:"created_at"`
	TTL       int64       `dynamodbav:"ttl,omitempty"`
	// Location is where the photo was taken, set when it becomes READY. Nil on a pending photo,
	// and on a ready one from before locations were stored until it is backfilled.
	Location *geo.Location `dynamodbav:"location,omitempty"`
}

func PhotoSortKey(photoID string) string {
	return PhotoSortKeyPrefix + photoID
}

// PhotoS3Key is where a photo's bytes live: <userID>/<photoID>.
func PhotoS3Key(userID, photoID string) string {
	return userID + "/" + photoID
}

// ParsePhotoS3Key splits an S3 key made by PhotoS3Key back into its user and photo ids.
func ParsePhotoS3Key(key string) (userID, photoID string, ok bool) {
	userID, photoID, ok = strings.Cut(key, "/")
	if !ok || userID == "" || photoID == "" || strings.Contains(photoID, "/") {
		return "", "", false
	}
	return userID, photoID, true
}

type NewPhoto struct {
	UserID    string
	ID        string
	Name      string
	Latitude  float64
	Longitude float64
	TakenAt   time.Time
}

type PhotosRepository interface {
	// CreatePendingPhoto writes the photo's metadata with status PENDING, expiring at expiresAt
	// unless MarkPhotoReady is called first.
	CreatePendingPhoto(ctx context.Context, photo NewPhoto, expiresAt time.Time) (*Photo, error)
	// MarkPhotoReady sets the photo's status to READY and its location, and clears its TTL. It
	// returns false if the photo doesn't exist (it expired or was deleted before its upload
	// landed).
	MarkPhotoReady(ctx context.Context, userID, photoID string, location geo.Location) (bool, error)
	// SetPhotoLocation replaces the photo's location, and returns false if the photo doesn't
	// exist.
	SetPhotoLocation(ctx context.Context, userID, photoID string, location geo.Location) (bool, error)
	// GetPhoto returns the user's photo with the given id, whatever its status, or nil if it
	// doesn't exist.
	GetPhoto(ctx context.Context, userID, photoID string) (*Photo, error)
	// ListReadyPhotos returns the user's READY photos.
	ListReadyPhotos(ctx context.Context, userID string) ([]Photo, error)
	// DeletePhoto deletes the photo's record, and returns false if it doesn't exist. The S3
	// object is deleted asynchronously by the stream Lambda.
	DeletePhoto(ctx context.Context, userID, photoID string) (bool, error)
	// ScanPhotos calls visit with every user's photos, whatever their status, a page at a
	// time. It reads the whole table, so it is for maintenance jobs, not requests.
	ScanPhotos(ctx context.Context, visit func([]Photo) error) error
}

type PhotosRepositoryImpl struct {
	tableName string
	client    DynamoDBAPI
	now       func() time.Time
}

func NewPhotosRepository(tableName string, client DynamoDBAPI) PhotosRepository {
	return &PhotosRepositoryImpl{
		tableName: tableName,
		client:    client,
		now:       time.Now,
	}
}

func photoKey(userID, photoID string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		PartitionKeyAttribute: &types.AttributeValueMemberS{Value: UserPartitionKey(userID)},
		SortKeyAttribute:      &types.AttributeValueMemberS{Value: PhotoSortKey(photoID)},
	}
}

func (r *PhotosRepositoryImpl) CreatePendingPhoto(ctx context.Context, newPhoto NewPhoto, expiresAt time.Time) (*Photo, error) {
	photo := Photo{
		PK:        UserPartitionKey(newPhoto.UserID),
		SK:        PhotoSortKey(newPhoto.ID),
		ID:        newPhoto.ID,
		UserID:    newPhoto.UserID,
		Name:      newPhoto.Name,
		Latitude:  newPhoto.Latitude,
		Longitude: newPhoto.Longitude,
		TakenAt:   newPhoto.TakenAt.Unix(),
		S3Key:     PhotoS3Key(newPhoto.UserID, newPhoto.ID),
		Status:    PhotoStatusPending,
		CreatedAt: r.now().UnixMilli(),
		TTL:       expiresAt.Unix(),
	}

	av, err := attributevalue.MarshalMap(photo)
	if err != nil {
		return nil, err
	}

	// Photo ids are fresh UUIDs, so the condition only guards against overwriting a photo.
	_, err = r.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(r.tableName),
		Item:                av,
		ConditionExpression: aws.String("attribute_not_exists(" + PartitionKeyAttribute + ")"),
	})
	if err != nil {
		return nil, err
	}
	return &photo, nil
}

func (r *PhotosRepositoryImpl) MarkPhotoReady(ctx context.Context, userID, photoID string, location geo.Location) (bool, error) {
	return r.updateExistingPhoto(ctx, userID, photoID, location,
		"SET #status = :ready, #location = :location REMOVE #ttl",
		map[string]string{"#status": "status", "#ttl": TTLAttribute},
		map[string]types.AttributeValue{
			":ready": &types.AttributeValueMemberS{Value: string(PhotoStatusReady)},
		})
}

func (r *PhotosRepositoryImpl) SetPhotoLocation(ctx context.Context, userID, photoID string, location geo.Location) (bool, error) {
	return r.updateExistingPhoto(ctx, userID, photoID, location, "SET #location = :location", nil, nil)
}

// updateExistingPhoto applies an update that sets the photo's location, only if the photo
// exists, and returns false if it doesn't.
func (r *PhotosRepositoryImpl) updateExistingPhoto(ctx context.Context, userID, photoID string, location geo.Location,
	update string, names map[string]string, values map[string]types.AttributeValue) (bool, error) {
	locationValue, err := attributevalue.Marshal(location)
	if err != nil {
		return false, err
	}
	if names == nil {
		names = map[string]string{}
	}
	if values == nil {
		values = map[string]types.AttributeValue{}
	}
	names["#location"] = "location"
	values[":location"] = locationValue

	_, err = r.client.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 aws.String(r.tableName),
		Key:                       photoKey(userID, photoID),
		ConditionExpression:       aws.String("attribute_exists(" + PartitionKeyAttribute + ")"),
		UpdateExpression:          aws.String(update),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
	})
	var conditionFailed *types.ConditionalCheckFailedException
	if errors.As(err, &conditionFailed) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (r *PhotosRepositoryImpl) GetPhoto(ctx context.Context, userID, photoID string) (*Photo, error) {
	out, err := r.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(r.tableName),
		Key:       photoKey(userID, photoID),
	})
	if err != nil {
		return nil, err
	}
	if out.Item == nil {
		return nil, nil
	}

	var photo Photo
	if err := attributevalue.UnmarshalMap(out.Item, &photo); err != nil {
		return nil, err
	}
	return &photo, nil
}

func (r *PhotosRepositoryImpl) ListReadyPhotos(ctx context.Context, userID string) ([]Photo, error) {
	photos := []Photo{}
	var startKey map[string]types.AttributeValue
	for {
		out, err := r.client.Query(ctx, &dynamodb.QueryInput{
			TableName:              aws.String(r.tableName),
			KeyConditionExpression: aws.String("#pk = :pk AND begins_with(#sk, :photo)"),
			FilterExpression:       aws.String("#status = :ready"),
			ExpressionAttributeNames: map[string]string{
				"#pk":     PartitionKeyAttribute,
				"#sk":     SortKeyAttribute,
				"#status": "status",
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":pk":    &types.AttributeValueMemberS{Value: UserPartitionKey(userID)},
				":photo": &types.AttributeValueMemberS{Value: PhotoSortKeyPrefix},
				":ready": &types.AttributeValueMemberS{Value: string(PhotoStatusReady)},
			},
			ExclusiveStartKey: startKey,
		})
		if err != nil {
			return nil, err
		}

		var page []Photo
		if err := attributevalue.UnmarshalListOfMaps(out.Items, &page); err != nil {
			return nil, err
		}
		photos = append(photos, page...)

		if len(out.LastEvaluatedKey) == 0 {
			return photos, nil
		}
		startKey = out.LastEvaluatedKey
	}
}

func (r *PhotosRepositoryImpl) DeletePhoto(ctx context.Context, userID, photoID string) (bool, error) {
	_, err := r.client.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:           aws.String(r.tableName),
		Key:                 photoKey(userID, photoID),
		ConditionExpression: aws.String("attribute_exists(" + PartitionKeyAttribute + ")"),
	})
	var conditionFailed *types.ConditionalCheckFailedException
	if errors.As(err, &conditionFailed) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (r *PhotosRepositoryImpl) ScanPhotos(ctx context.Context, visit func([]Photo) error) error {
	var startKey map[string]types.AttributeValue
	for {
		out, err := r.client.Scan(ctx, &dynamodb.ScanInput{
			TableName:                aws.String(r.tableName),
			FilterExpression:         aws.String("begins_with(#sk, :photo)"),
			ExpressionAttributeNames: map[string]string{"#sk": SortKeyAttribute},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":photo": &types.AttributeValueMemberS{Value: PhotoSortKeyPrefix},
			},
			ExclusiveStartKey: startKey,
		})
		if err != nil {
			return err
		}

		var page []Photo
		if err := attributevalue.UnmarshalListOfMaps(out.Items, &page); err != nil {
			return err
		}
		if len(page) > 0 {
			if err := visit(page); err != nil {
				return err
			}
		}

		if len(out.LastEvaluatedKey) == 0 {
			return nil
		}
		startKey = out.LastEvaluatedKey
	}
}
