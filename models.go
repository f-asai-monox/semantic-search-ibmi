package main

// Product はIBM i (AS/400)の商品マスター（SHOHIN）を表す構造体
type Product struct {
	Code        string    `json:"code"`        // SHPCD: 商品コード
	Name        string    `json:"name"`        // SHPNM: 商品名
	Category    string    `json:"category"`    // SHPCT: カテゴリ
	Description string    `json:"description"` // SHPSP: 商品説明
	Vector      []float32 `json:"-"`           // ベクトルデータ（検索用）
}

// Category はカテゴリ一覧の1件を表す（プルダウン表示用）
type Category struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// SearchResult は検索結果を表す構造体
type SearchResult struct {
	Product    Product `json:"product"`
	Score      float64 `json:"score"`      // 類似度スコア（0-1）
	MatchType  string  `json:"matchType"`  // マッチタイプ（keyword/semantic）
	MatchField string  `json:"matchField"` // マッチしたフィールド
}

// VectorizeRequest はベクトル化リクエスト
type VectorizeRequest struct {
	Products []Product `json:"products"`
}

// VectorizeResponse はベクトル化レスポンス
type VectorizeResponse struct {
	Success       bool   `json:"success"`
	Message       string `json:"message"`
	VectorizedCount int  `json:"vectorizedCount"`
}

// SearchRequest は検索リクエスト
type SearchRequest struct {
	Query    string `json:"query"`
	Limit    int    `json:"limit"`
	Category string `json:"category"` // 任意：カテゴリで絞り込み（空ならフィルタなし）
}

// SearchResponse は検索レスポンス
type SearchResponse struct {
	Query          string         `json:"query"`
	KeywordResults []SearchResult `json:"keywordResults"`
	SemanticResults []SearchResult `json:"semanticResults"`
}

// CompareSearchResponse は検索比較レスポンス
type CompareSearchResponse struct {
	Query           string         `json:"query"`
	KeywordResults  []SearchResult `json:"keywordResults"`
	SemanticResults []SearchResult `json:"semanticResults"`
}
