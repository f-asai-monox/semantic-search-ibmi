package main

import (
	"context"
	"fmt"
	"log"
	"time"
)

// SyncService はAS/400とベクトルストアの同期を管理する
type SyncService struct {
	as400Client  *AS400Client
	db           VectorDB
	cohereClient *CohereClient
	tableName    string
}

// SyncResult は同期結果を表す
type SyncResult struct {
	Success         bool      `json:"success"`
	Message         string    `json:"message"`
	FetchedCount    int       `json:"fetchedCount"`
	VectorizedCount int       `json:"vectorizedCount"`
	Duration        string    `json:"duration"`
	Timestamp       time.Time `json:"timestamp"`
}

// NewSyncService は新しいSyncServiceを作成する
func NewSyncService(as400Client *AS400Client, db VectorDB, cohereClient *CohereClient, tableName string) *SyncService {
	return &SyncService{
		as400Client:  as400Client,
		db:           db,
		cohereClient: cohereClient,
		tableName:    tableName,
	}
}

// SyncAll はAS/400からデータを取得し、ベクトル化してPostgreSQLに保存する（一括処理）
func (s *SyncService) SyncAll(ctx context.Context, limit int) (*SyncResult, error) {
	startTime := time.Now()
	result := &SyncResult{
		Timestamp: startTime,
	}

	// Cohereクライアントが必要
	if s.cohereClient == nil {
		result.Message = "Cohereクライアントが初期化されていません"
		return result, fmt.Errorf("cohere client not initialized")
	}

	// Step 1: AS/400からデータ取得
	log.Printf("[Sync] Step 1: AS/400からデータ取得中...")
	products, err := s.as400Client.FetchProducts(s.tableName, limit)
	if err != nil {
		result.Message = fmt.Sprintf("AS/400からのデータ取得に失敗: %v", err)
		return result, err
	}
	result.FetchedCount = len(products)
	log.Printf("[Sync] %d件のデータを取得しました", len(products))

	if len(products) == 0 {
		result.Success = true
		result.Message = "取得するデータがありませんでした"
		result.Duration = time.Since(startTime).String()
		return result, nil
	}

	// Step 2: ベクトル化してPostgreSQLに保存
	log.Printf("[Sync] Step 2: ベクトル化してPostgreSQLに保存中...")
	vectorizedCount, err := s.vectorizeAndSave(ctx, products)
	if err != nil {
		result.Message = fmt.Sprintf("ベクトル化・保存に失敗: %v", err)
		return result, err
	}
	result.VectorizedCount = vectorizedCount
	log.Printf("[Sync] %d件をベクトル化・保存しました", vectorizedCount)

	result.Success = true
	result.Message = fmt.Sprintf("同期完了: %d件取得, %d件ベクトル化・保存",
		result.FetchedCount, result.VectorizedCount)
	result.Duration = time.Since(startTime).String()

	return result, nil
}

// vectorizeAndSave は商品データをベクトル化してDBに保存する
func (s *SyncService) vectorizeAndSave(ctx context.Context, products []Product) (int, error) {
	if len(products) == 0 {
		return 0, nil
	}

	// バッチサイズ（Cohere APIの制限を考慮）
	batchSize := 96
	vectorizedCount := 0

	for i := 0; i < len(products); i += batchSize {
		end := i + batchSize
		if end > len(products) {
			end = len(products)
		}
		batch := products[i:end]

		// テキスト生成（商品名 + カテゴリ + 説明を結合）+ メタデータ生成（カテゴリ）
		texts := make([]string, len(batch))
		codes := make([]string, len(batch))
		metadatas := make([]map[string]any, len(batch))
		for j, p := range batch {
			texts[j] = p.Name + " " + p.Category + " " + p.Description
			codes[j] = p.Code
			meta := map[string]any{}
			if p.Category != "" {
				meta["category"] = p.Category
			}
			metadatas[j] = meta
		}

		// ベクトル化
		embeddings, err := s.cohereClient.GenerateEmbeddings(ctx, texts, "search_document")
		if err != nil {
			log.Printf("[Sync] Batch %d-%d ベクトル化エラー: %v", i, end, err)
			continue
		}

		// DBに保存（CODE + ベクトル + メタデータ）
		if err := s.db.UpsertProductVectors(ctx, codes, embeddings, metadatas); err != nil {
			log.Printf("[Sync] Batch %d-%d DB保存エラー: %v", i, end, err)
			continue
		}

		vectorizedCount += len(batch)
		log.Printf("[Sync] Batch %d-%d 完了 (%d/%d)", i, end, vectorizedCount, len(products))
	}

	return vectorizedCount, nil
}

// FetchProductsFromAS400 はAS/400から商品データを取得する（検索結果表示用）
func (s *SyncService) FetchProductsFromAS400(ctx context.Context, codes []string) ([]Product, error) {
	if s.as400Client == nil {
		return nil, fmt.Errorf("AS/400クライアントが接続されていません")
	}

	return s.as400Client.FetchProductsByCodes(s.tableName, codes)
}

// FetchAllProductsFromAS400 はAS/400から全商品データを取得する
func (s *SyncService) FetchAllProductsFromAS400(ctx context.Context, limit int) ([]Product, error) {
	if s.as400Client == nil {
		return nil, fmt.Errorf("AS/400クライアントが接続されていません")
	}

	return s.as400Client.FetchProducts(s.tableName, limit)
}

// SearchProductsByKeywordOnAS400 はDB2 LIKE検索で商品を取得する（任意でカテゴリ絞り込み）
func (s *SyncService) SearchProductsByKeywordOnAS400(ctx context.Context, keyword, category string, limit int) ([]Product, error) {
	if s.as400Client == nil {
		return nil, fmt.Errorf("AS/400クライアントが接続されていません")
	}
	return s.as400Client.SearchProductsByKeyword(s.tableName, keyword, category, limit)
}

// FetchCategoriesFromAS400 はAS/400からカテゴリ一覧 (コード+名前) を取得する
func (s *SyncService) FetchCategoriesFromAS400(ctx context.Context) ([]Category, error) {
	if s.as400Client == nil {
		return nil, fmt.Errorf("AS/400クライアントが接続されていません")
	}
	return s.as400Client.FetchCategories(s.tableName)
}
