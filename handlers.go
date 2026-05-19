package main

import (
	"context"
	"log"
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
)

// AppHandler はアプリケーションのハンドラーを保持する構造体
type AppHandler struct {
	cohereClient     *CohereClient
	db               VectorDB
	syncService      *SyncService
	vectorStoreType  string
}

// NewAppHandler は新しいAppHandlerを作成する
func NewAppHandler(cohereClient *CohereClient, db VectorDB, syncService *SyncService, vectorStoreType string) *AppHandler {
	return &AppHandler{
		cohereClient:    cohereClient,
		db:              db,
		syncService:     syncService,
		vectorStoreType: vectorStoreType,
	}
}

// GetProducts は商品一覧をAS/400から取得して返す
func (h *AppHandler) GetProducts(c echo.Context) error {
	ctx := c.Request().Context()

	if h.syncService == nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{
			"error": "AS/400接続が設定されていません",
		})
	}

	// AS/400から商品データを取得
	products, err := h.syncService.FetchAllProductsFromAS400(ctx, 1000)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "商品データの取得に失敗しました: " + err.Error(),
		})
	}

	// PostgreSQLからベクトル化済み件数を取得
	vectorizedCount, _ := h.db.GetStats(ctx)

	return c.JSON(http.StatusOK, map[string]interface{}{
		"products":        products,
		"totalCount":      len(products),
		"vectorizedCount": vectorizedCount,
	})
}

// CompareSearch はキーワード検索とセマンティック検索を両方実行して比較する
func (h *AppHandler) CompareSearch(c echo.Context) error {
	ctx := c.Request().Context()

	var req SearchRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "リクエストの解析に失敗しました",
		})
	}

	if req.Query == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{
			"error": "検索クエリが空です",
		})
	}

	if req.Limit <= 0 {
		req.Limit = 10
	}

	category := strings.TrimSpace(req.Category)

	// キーワード検索（AS/400から直接 LIKE）
	keywordResults, err := h.keywordSearchAS400(ctx, req.Query, category, req.Limit)
	if err != nil {
		log.Printf("[CompareSearch] キーワード検索エラー: %v", err)
		keywordResults = []SearchResult{}
	}

	// セマンティック検索（ベクトル検索 + メタデータフィルタ → AS/400詳細取得）
	semanticResults, err := h.semanticSearchWithAS400(ctx, req.Query, category, req.Limit)
	if err != nil {
		log.Printf("[CompareSearch] セマンティック検索エラー: %v", err)
		semanticResults = []SearchResult{}
	}

	return c.JSON(http.StatusOK, CompareSearchResponse{
		Query:           req.Query,
		KeywordResults:  keywordResults,
		SemanticResults: semanticResults,
	})
}

// keywordSearchAS400 はDB2 LIKE検索でキーワードヒットを取得する
func (h *AppHandler) keywordSearchAS400(ctx context.Context, query, category string, limit int) ([]SearchResult, error) {
	if h.syncService == nil {
		return []SearchResult{}, nil
	}

	products, err := h.syncService.SearchProductsByKeywordOnAS400(ctx, query, category, limit)
	if err != nil {
		return nil, err
	}

	lowerQuery := strings.ToLower(query)
	results := make([]SearchResult, 0, len(products))
	for _, p := range products {
		// マッチ箇所判定（DB2側でMATCH_FIELD順に並んでいるのでscoreはマッチ位置で簡易付与）
		matchField := "description"
		score := 0.6
		if strings.Contains(strings.ToLower(p.Name), lowerQuery) {
			matchField = "name"
			score = 1.0
		}

		results = append(results, SearchResult{
			Product:    p,
			Score:      score,
			MatchType:  "keyword",
			MatchField: matchField,
		})
	}

	return results, nil
}

// semanticSearchWithAS400 はベクトル検索後にAS/400から詳細を取得する
// category が指定されていれば S3 Vectors 側でメタデータフィルタを適用する
func (h *AppHandler) semanticSearchWithAS400(ctx context.Context, query, category string, limit int) ([]SearchResult, error) {
	if h.cohereClient == nil {
		return []SearchResult{}, nil
	}

	// クエリをベクトル化
	queryVector, err := h.cohereClient.GenerateEmbedding(ctx, query, "search_query")
	if err != nil {
		return nil, err
	}

	// メタデータフィルタ構築
	var filter map[string]any
	if category != "" {
		filter = map[string]any{"category": category}
	}

	// ベクトルストアでベクトル検索（CODEとスコアのみ）
	codeResults, err := h.db.SemanticSearch(ctx, queryVector, filter, limit)
	if err != nil {
		return nil, err
	}

	if len(codeResults) == 0 {
		return []SearchResult{}, nil
	}

	// AS/400から詳細データを取得
	codes := make([]string, len(codeResults))
	scoreMap := make(map[string]float64)
	for i, cr := range codeResults {
		codes[i] = cr.Code
		scoreMap[cr.Code] = cr.Score
	}

	products, err := h.syncService.FetchProductsFromAS400(ctx, codes)
	if err != nil {
		return nil, err
	}

	// 結果を組み立て
	var results []SearchResult
	for _, p := range products {
		score, ok := scoreMap[p.Code]
		if !ok {
			score = 0
		}
		results = append(results, SearchResult{
			Product:    p,
			Score:      score,
			MatchType:  "semantic",
			MatchField: "combined",
		})
	}

	return results, nil
}

// GetCategories はAS/400から取得したカテゴリ一覧 (コード+名前) を返す（フロントのプルダウン用）
func (h *AppHandler) GetCategories(c echo.Context) error {
	ctx := c.Request().Context()

	if h.syncService == nil {
		return c.JSON(http.StatusOK, map[string]interface{}{
			"categories": []Category{},
		})
	}

	categories, err := h.syncService.FetchCategoriesFromAS400(ctx)
	if err != nil {
		log.Printf("[GetCategories] カテゴリ取得エラー: %v", err)
		return c.JSON(http.StatusOK, map[string]interface{}{
			"categories": []Category{},
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"categories": categories,
	})
}

// GetStats は統計情報を返す
func (h *AppHandler) GetStats(c echo.Context) error {
	ctx := c.Request().Context()

	vectorizedCount, err := h.db.GetStats(ctx)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{
			"error": "統計情報の取得に失敗しました: " + err.Error(),
		})
	}

	return c.JSON(http.StatusOK, map[string]interface{}{
		"vectorizedCount": vectorizedCount,
	})
}

// SyncFromAS400 はAS/400からデータを取得してベクトル化・保存する（一括処理）
func (h *AppHandler) SyncFromAS400(c echo.Context) error {
	ctx := c.Request().Context()

	if h.syncService == nil {
		return c.JSON(http.StatusServiceUnavailable, map[string]string{
			"error": "AS/400接続が設定されていません",
		})
	}

	// リクエストからlimitを取得（デフォルト1000）
	var req struct {
		Limit int `json:"limit"`
	}
	if err := c.Bind(&req); err != nil {
		req.Limit = 1000
	}
	if req.Limit <= 0 {
		req.Limit = 1000
	}

	result, err := h.syncService.SyncAll(ctx, req.Limit)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, result)
	}

	return c.JSON(http.StatusOK, result)
}

// SyncStatus はAS/400接続状態を返す
func (h *AppHandler) SyncStatus(c echo.Context) error {
	ctx := c.Request().Context()

	vectorizedCount, _ := h.db.GetStats(ctx)

	status := map[string]interface{}{
		"as400Connected":   h.syncService != nil,
		"cohereConnected":  h.cohereClient != nil,
		"vectorizedCount":  vectorizedCount,
		"vectorStoreType":  h.vectorStoreType,
	}

	return c.JSON(http.StatusOK, status)
}
