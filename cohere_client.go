package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
)

// CohereClient はAWS BedrockのCohere Embeddingを呼び出すクライアント
type CohereClient struct {
	client  *bedrockruntime.Client
	modelID string
	region  string
}

// CohereEmbeddingRequest はCohere Embedding APIのリクエスト構造体
type CohereEmbeddingRequest struct {
	Texts          []string `json:"texts"`
	InputType      string   `json:"input_type"`
	EmbeddingTypes []string `json:"embedding_types,omitempty"`
	Truncate       string   `json:"truncate,omitempty"`
}

// CohereEmbeddingsByType は埋め込みの型別データ
type CohereEmbeddingsByType struct {
	Float [][]float32 `json:"float"`
}

// CohereEmbeddingResponse はCohere Embedding APIのレスポンス構造体
type CohereEmbeddingResponse struct {
	Embeddings   CohereEmbeddingsByType `json:"embeddings"`
	ID           string                 `json:"id"`
	ResponseType string                 `json:"response_type"`
	Texts        []string               `json:"texts"`
}

// NewCohereClient は新しいCohereClientを作成する
func NewCohereClient(ctx context.Context, region string) (*CohereClient, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
	if err != nil {
		return nil, fmt.Errorf("failed to load AWS config: %w", err)
	}

	client := bedrockruntime.NewFromConfig(cfg)

	return &CohereClient{
		client:  client,
		modelID: "cohere.embed-multilingual-v3",
		region:  region,
	}, nil
}

// GenerateEmbeddings は複数のテキストのベクトルを生成する
func (c *CohereClient) GenerateEmbeddings(ctx context.Context, texts []string, inputType string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, fmt.Errorf("no texts provided")
	}

	// テキストを2048文字に切り詰め（Cohere multilingual v3の制限）
	truncatedTexts := make([]string, len(texts))
	for i, text := range texts {
		if len(text) > 2048 {
			truncatedTexts[i] = text[:2048]
		} else {
			truncatedTexts[i] = text
		}
	}

	// リクエスト準備
	request := CohereEmbeddingRequest{
		Texts:          truncatedTexts,
		InputType:      inputType,
		EmbeddingTypes: []string{"float"},
		Truncate:       "END",
	}

	requestBody, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// Bedrock API呼び出し
	input := &bedrockruntime.InvokeModelInput{
		ModelId:     aws.String(c.modelID),
		ContentType: aws.String("application/json"),
		Accept:      aws.String("application/json"),
		Body:        requestBody,
	}

	response, err := c.client.InvokeModel(ctx, input)
	if err != nil {
		return nil, fmt.Errorf("bedrock invoke model failed: %w", err)
	}

	// レスポンス解析
	var cohereResponse CohereEmbeddingResponse
	if err := json.Unmarshal(response.Body, &cohereResponse); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}

	if len(cohereResponse.Embeddings.Float) == 0 {
		return nil, fmt.Errorf("no embeddings returned")
	}

	log.Printf("[Cohere] Generated %d embeddings (dimension: %d)",
		len(cohereResponse.Embeddings.Float),
		len(cohereResponse.Embeddings.Float[0]))

	return cohereResponse.Embeddings.Float, nil
}

// GenerateEmbedding は単一のテキストのベクトルを生成する
func (c *CohereClient) GenerateEmbedding(ctx context.Context, text string, inputType string) ([]float32, error) {
	embeddings, err := c.GenerateEmbeddings(ctx, []string{text}, inputType)
	if err != nil {
		return nil, err
	}
	if len(embeddings) == 0 {
		return nil, fmt.Errorf("no embedding generated")
	}
	return embeddings[0], nil
}

// CosineSimilarity は2つのベクトル間のコサイン類似度を計算する
func CosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}

	var dotProduct, normA, normB float64
	for i := range a {
		dotProduct += float64(a[i]) * float64(b[i])
		normA += float64(a[i]) * float64(a[i])
		normB += float64(b[i]) * float64(b[i])
	}

	if normA == 0 || normB == 0 {
		return 0
	}

	return dotProduct / (sqrt(normA) * sqrt(normB))
}

func sqrt(x float64) float64 {
	if x <= 0 {
		return 0
	}
	z := x
	for i := 0; i < 100; i++ {
		next := (z + x/z) / 2
		if abs(next-z) < 1e-10 {
			break
		}
		z = next
	}
	return z
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
