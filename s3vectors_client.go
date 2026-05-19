package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3vectors"
	"github.com/aws/aws-sdk-go-v2/service/s3vectors/document"
	"github.com/aws/aws-sdk-go-v2/service/s3vectors/types"
)

// VectorStore はAmazon S3 Vectorsを使用するベクトルストア
type VectorStore struct {
	client     *s3vectors.Client
	bucketName string
	indexName  string
}

// NewVectorStore は新しいVectorStoreを作成する
func NewVectorStore(ctx context.Context, region string) (*VectorStore, error) {
	bucketName := getEnv("S3V_BUCKET_NAME", "")
	indexName := getEnv("S3V_INDEX_NAME", "")

	if bucketName == "" || indexName == "" {
		return nil, fmt.Errorf("S3V_BUCKET_NAME and S3V_INDEX_NAME are required")
	}

	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	client := s3vectors.NewFromConfig(cfg)

	log.Printf("[VectorStore] S3 Vectorsに接続しました (bucket=%s, index=%s)", bucketName, indexName)

	return &VectorStore{
		client:     client,
		bucketName: bucketName,
		indexName:  indexName,
	}, nil
}

// InitSchema はVector BucketとIndexを作成する
func (v *VectorStore) InitSchema(ctx context.Context) error {
	// Vector Bucket作成
	_, err := v.client.CreateVectorBucket(ctx, &s3vectors.CreateVectorBucketInput{
		VectorBucketName: aws.String(v.bucketName),
	})
	if err != nil {
		var conflict *types.ConflictException
		if !errors.As(err, &conflict) {
			return fmt.Errorf("failed to create vector bucket: %w", err)
		}
		log.Printf("[VectorStore] Vector Bucket already exists, skipping")
	}

	// Index作成（1024次元、cosine距離）
	_, err = v.client.CreateIndex(ctx, &s3vectors.CreateIndexInput{
		VectorBucketName: aws.String(v.bucketName),
		IndexName:        aws.String(v.indexName),
		Dimension:        aws.Int32(1024),
		DistanceMetric:   types.DistanceMetricCosine,
		DataType:         types.DataTypeFloat32,
	})
	if err != nil {
		var conflict *types.ConflictException
		if !errors.As(err, &conflict) {
			return fmt.Errorf("failed to create index: %w", err)
		}
		log.Printf("[VectorStore] Index already exists, skipping")
	}

	log.Println("[VectorStore] スキーマを初期化しました")
	return nil
}

// UpsertProductVector は商品コードとベクトルを保存する
func (v *VectorStore) UpsertProductVector(ctx context.Context, code string, vector []float32, metadata map[string]any) error {
	return v.UpsertProductVectors(ctx, []string{code}, [][]float32{vector}, []map[string]any{metadata})
}

// UpsertProductVectors は複数の商品コードとベクトルを一括保存する（500件ずつバッチ処理）
// metadatas は各ベクトルに対応するメタデータ。nilまたは長さ0の場合はメタデータなしで保存する。
func (v *VectorStore) UpsertProductVectors(ctx context.Context, codes []string, vectors [][]float32, metadatas []map[string]any) error {
	if len(codes) != len(vectors) {
		return fmt.Errorf("codes and vectors length mismatch")
	}
	if metadatas != nil && len(metadatas) != len(codes) {
		return fmt.Errorf("metadatas length mismatch")
	}

	batchSize := 500
	for i := 0; i < len(codes); i += batchSize {
		end := i + batchSize
		if end > len(codes) {
			end = len(codes)
		}

		putInputs := make([]types.PutInputVector, end-i)
		for j := i; j < end; j++ {
			data := make([]float32, len(vectors[j]))
			copy(data, vectors[j])
			input := types.PutInputVector{
				Key:  aws.String(codes[j]),
				Data: &types.VectorDataMemberFloat32{Value: data},
			}
			if metadatas != nil && len(metadatas[j]) > 0 {
				input.Metadata = document.NewLazyDocument(metadatas[j])
			}
			putInputs[j-i] = input
		}

		_, err := v.client.PutVectors(ctx, &s3vectors.PutVectorsInput{
			VectorBucketName: aws.String(v.bucketName),
			IndexName:        aws.String(v.indexName),
			Vectors:          putInputs,
		})
		if err != nil {
			return fmt.Errorf("failed to put vectors (batch %d-%d): %w", i, end, err)
		}
	}

	return nil
}

// SemanticSearch はベクトル類似度検索を実行し、商品コードと類似度を返す
// filter にメタデータの絞り込み条件（例: {"category": "工具"}）を渡せる。空またはnilでフィルタなし。
func (v *VectorStore) SemanticSearch(ctx context.Context, queryVector []float32, filter map[string]any, limit int) ([]CodeWithScore, error) {
	queryData := make([]float32, len(queryVector))
	copy(queryData, queryVector)

	input := &s3vectors.QueryVectorsInput{
		VectorBucketName: aws.String(v.bucketName),
		IndexName:        aws.String(v.indexName),
		QueryVector:      &types.VectorDataMemberFloat32{Value: queryData},
		TopK:             aws.Int32(int32(limit)),
		ReturnDistance:   true,
	}
	if len(filter) > 0 {
		input.Filter = document.NewLazyDocument(filter)
	}

	output, err := v.client.QueryVectors(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("failed to query vectors: %w", err)
	}

	var results []CodeWithScore
	for _, vec := range output.Vectors {
		// コサイン距離→類似度に変換: similarity = 1 - distance
		similarity := 1.0 - float64(aws.ToFloat32(vec.Distance))
		results = append(results, CodeWithScore{
			Code:  aws.ToString(vec.Key),
			Score: similarity,
		})
	}

	return results, nil
}

// GetStats はベクトル件数を取得する
func (v *VectorStore) GetStats(ctx context.Context) (total int, err error) {
	var nextToken *string
	for {
		output, err := v.client.ListVectors(ctx, &s3vectors.ListVectorsInput{
			VectorBucketName: aws.String(v.bucketName),
			IndexName:        aws.String(v.indexName),
			MaxResults:       aws.Int32(500),
			NextToken:        nextToken,
		})
		if err != nil {
			return 0, fmt.Errorf("failed to list vectors: %w", err)
		}

		total += len(output.Vectors)

		if output.NextToken == nil || *output.NextToken == "" {
			break
		}
		nextToken = output.NextToken
	}

	return total, nil
}

// Close はリソースを解放する（S3 Vectorsはサーバーレスのため何もしない）
func (v *VectorStore) Close() error {
	return nil
}
