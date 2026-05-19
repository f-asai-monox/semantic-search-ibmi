package main

import (
	"context"
	"os"
)

// VectorDB はベクトルストアの共通インターフェース
// pgvector (Database) と Amazon S3 Vectors (VectorStore) の両方がこのインターフェースを実装する
type VectorDB interface {
	InitSchema(ctx context.Context) error
	UpsertProductVectors(ctx context.Context, codes []string, vectors [][]float32, metadatas []map[string]any) error
	SemanticSearch(ctx context.Context, queryVector []float32, filter map[string]any, limit int) ([]CodeWithScore, error)
	GetStats(ctx context.Context) (total int, err error)
	Close() error
}

// CodeWithScore は商品コードとスコアのペア
type CodeWithScore struct {
	Code  string  `json:"code"`
	Score float64 `json:"score"`
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
