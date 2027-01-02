package qdrant

import (
	"context"
	"fmt"
	sdk "github.com/qdrant/go-client/qdrant"
)

func completed(result *sdk.UpdateResult, err error) error {
	if err != nil {
		return err
	}
	if result.GetStatus() != sdk.UpdateStatus_Completed {
		return fmt.Errorf("Qdrant operation incomplete: %v", result.GetStatus())
	}
	return nil
}

// EnsureCollection never drops or recreates an incompatible collection.
func (c *Client) EnsureCollection(ctx context.Context) error {
	exists, err := c.db.CollectionExists(ctx, c.collection)
	if err != nil {
		return err
	}
	if !exists {
		err = c.db.CreateCollection(ctx, &sdk.CreateCollection{CollectionName: c.collection, VectorsConfig: sdk.NewVectorsConfig(&sdk.VectorParams{Size: Dimensions, Distance: sdk.Distance_Cosine})})
		if err != nil {
			return err
		}
	}
	info, err := c.db.GetCollectionInfo(ctx, c.collection)
	if err != nil {
		return err
	}
	params := info.GetConfig().GetParams().GetVectorsConfig().GetParams()
	if params.GetSize() != Dimensions || params.GetDistance() != sdk.Distance_Cosine {
		return fmt.Errorf("collection %s requires one unnamed %d-dimensional cosine vector", c.collection, Dimensions)
	}
	for _, field := range []string{"user_id", "document_id", "generation", "index_version"} {
		typ, want := sdk.FieldType_FieldTypeInteger, sdk.PayloadSchemaType_Integer
		if field == "index_version" {
			typ, want = sdk.FieldType_FieldTypeKeyword, sdk.PayloadSchemaType_Keyword
		}
		if index := info.GetPayloadSchema()[field]; index != nil {
			if index.GetDataType() != want {
				return fmt.Errorf("incompatible payload index: %s", field)
			}
			continue
		}
		if err := completed(c.db.CreateFieldIndex(ctx, &sdk.CreateFieldIndexCollection{CollectionName: c.collection, FieldName: field, FieldType: &typ, Wait: sdk.PtrOf(true)})); err != nil {
			return fmt.Errorf("index %s: %w", field, err)
		}
	}
	return nil
}
