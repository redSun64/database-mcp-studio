package router

import (
	"context"
	"fmt"
	"strings"

	"github.com/googleapis/mcp-toolbox/internal/sources"
	srcredis "github.com/googleapis/mcp-toolbox/internal/sources/redis"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func mongoObjects(ctx context.Context, src sources.Source) ([]ObjectSchema, error) {
	client := src.(interface{ MongoClient() *mongo.Client }).MongoClient()
	if client == nil {
		return nil, fmt.Errorf("mongodb client is nil")
	}
	databases, err := client.ListDatabaseNames(ctx, bson.D{})
	if err != nil {
		return nil, fmt.Errorf("list mongodb databases: %w", err)
	}
	objects := []ObjectSchema{}
	seenCollections := 0
	for _, dbName := range databases {
		if len(objects) >= 200 {
			break
		}
		if dbName == "admin" || dbName == "local" || dbName == "config" {
			continue
		}
		db := client.Database(dbName)
		collections, listErr := db.ListCollectionNames(ctx, bson.D{})
		if listErr != nil {
			continue
		}
		for _, collName := range collections {
			if len(objects) >= 200 {
				break
			}
			seenCollections++
			obj := ObjectSchema{
				Name:      dbName + "." + collName,
				Namespace: dbName,
				Type:      "collection",
			}
			seen := map[string]bool{}
			coll := db.Collection(collName)
			cur, idxErr := coll.Indexes().List(ctx)
			if idxErr == nil {
				var docs []bson.M
				if cur.All(ctx, &docs) == nil {
					for _, doc := range docs {
						name, _ := doc["name"].(string)
						unique, _ := doc["unique"].(bool)
						idx := IndexSchema{Name: name, Unique: unique}
						switch key := doc["key"].(type) {
						case bson.M:
							for field := range key {
								idx.Columns = append(idx.Columns, field)
								if !seen[field] {
									seen[field] = true
									obj.Columns = append(obj.Columns, ColumnSchema{Name: field, Type: "indexed", Nullable: true})
								}
							}
						case bson.D:
							for _, elem := range key {
								idx.Columns = append(idx.Columns, elem.Key)
								if !seen[elem.Key] {
									seen[elem.Key] = true
									obj.Columns = append(obj.Columns, ColumnSchema{Name: elem.Key, Type: "indexed", Nullable: true})
								}
							}
						}
						obj.Indexes = append(obj.Indexes, idx)
					}
				}
			}
			objects = append(objects, obj)
		}
	}
	_ = seenCollections
	return objects, nil
}

func redisObjects(ctx context.Context, src sources.Source) ([]ObjectSchema, error) {
	client := src.(interface{ RedisClient() srcredis.RedisClient }).RedisClient()
	if client == nil {
		return nil, fmt.Errorf("redis client is nil")
	}
	var keys []string
	cursor := "0"
	for len(keys) < 100 {
		cmd := client.Do(ctx, "SCAN", cursor, "COUNT", "100")
		raw, err := cmd.Result()
		if err != nil {
			if len(keys) > 0 {
				break // Partial scan is still useful for structure browsing.
			}
			return nil, fmt.Errorf("scan redis keys: %w", err)
		}
		arr, ok := raw.([]any)
		if !ok || len(arr) != 2 {
			break
		}
		if next, ok := arr[0].(string); ok {
			cursor = next
		} else {
			cursor = "0"
		}
		if batch, ok := arr[1].([]any); ok {
			for _, item := range batch {
				if key, ok := item.(string); ok {
					keys = append(keys, key)
					if len(keys) >= 100 {
						break
					}
				}
			}
		}
		if cursor == "0" {
			break
		}
	}
	objects := make([]ObjectSchema, 0, len(keys))
	for _, key := range keys {
		typ := "key"
		if result, err := client.Do(ctx, "TYPE", key).Result(); err == nil {
			if s, ok := result.(string); ok && s != "" {
				typ = s
			}
		}
		objects = append(objects, ObjectSchema{Name: key, Type: strings.ToLower(typ)})
	}
	return objects, nil
}
