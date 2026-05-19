//go:build !odbc
// +build !odbc

package main

import (
	"fmt"
	"os"
)

// AS400Client はIBM i (AS/400) への接続を管理するスタブ
// ODBC未インストール環境用
type AS400Client struct{}

// NewAS400ClientFromEnv は環境変数からAS400クライアントを作成する（スタブ）
func NewAS400ClientFromEnv() (*AS400Client, error) {
	return nil, fmt.Errorf("AS/400 ODBC support is not compiled in. Build with: go build -tags odbc")
}

// FetchProducts は商品マスタからデータを取得する（スタブ）
func (c *AS400Client) FetchProducts(tableName string, limit int) ([]Product, error) {
	return nil, fmt.Errorf("AS/400 ODBC support is not available")
}

// FetchProductByCode は商品コードで商品を取得する（スタブ）
func (c *AS400Client) FetchProductByCode(tableName, shpcd string) (*Product, error) {
	return nil, fmt.Errorf("AS/400 ODBC support is not available")
}

// FetchProductsByCodes は複数の商品コードで商品を取得する（スタブ）
func (c *AS400Client) FetchProductsByCodes(tableName string, codes []string) ([]Product, error) {
	return nil, fmt.Errorf("AS/400 ODBC support is not available")
}

// SearchProductsByKeyword はDB2 LIKE検索（スタブ）
func (c *AS400Client) SearchProductsByKeyword(tableName, keyword, category string, limit int) ([]Product, error) {
	return nil, fmt.Errorf("AS/400 ODBC support is not available")
}

// FetchCategories はカテゴリ一覧を取得する（スタブ）
func (c *AS400Client) FetchCategories(tableName string) ([]Category, error) {
	return nil, fmt.Errorf("AS/400 ODBC support is not available")
}

// Close は接続を閉じる（スタブ）
func (c *AS400Client) Close() error {
	return nil
}

func getEnvDefault(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}
