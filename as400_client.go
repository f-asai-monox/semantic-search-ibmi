//go:build odbc
// +build odbc

package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	_ "github.com/alexbrainman/odbc"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/transform"
)

// AS400Client はIBM i (AS/400) への ODBC接続を管理する
type AS400Client struct {
	db *sql.DB
}

// AS400Config はAS/400接続設定
type AS400Config struct {
	DSN      string // ODBCデータソース名
	Host     string // ホスト名/IPアドレス
	User     string // ユーザーID
	Password string // パスワード
	Library  string // ライブラリ名
}

// NewAS400Client は新しいAS400クライアントを作成する
func NewAS400Client(config *AS400Config) (*AS400Client, error) {
	var connStr string

	if config.DSN != "" {
		// DSN指定の場合
		connStr = fmt.Sprintf("DSN=%s;UID=%s;PWD=%s",
			config.DSN, config.User, config.Password)
	} else {
		// 直接接続の場合（IBM i Access ODBC Driver）
		// CCSID=1208 でUTF-8変換、UNICODESQL=1 でUnicodeサポート有効化
		connStr = fmt.Sprintf(
			"DRIVER={IBM i Access ODBC Driver};"+
				"SYSTEM=%s;"+
				"UID=%s;"+
				"PWD=%s;"+
				"DBQ=%s;"+
				"CMT=0;"+
				"NAM=1;"+
				"CCSID=1208;"+
				"UNICODESQL=1",
			config.Host, config.User, config.Password, config.Library)
	}

	db, err := sql.Open("odbc", connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to open AS/400 connection: %w", err)
	}

	// 接続テスト
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping AS/400: %w", err)
	}

	log.Printf("[AS400] 接続成功: %s", config.Host)

	return &AS400Client{db: db}, nil
}

// NewAS400ClientFromEnv は環境変数からAS400クライアントを作成する
func NewAS400ClientFromEnv() (*AS400Client, error) {
	config := &AS400Config{
		DSN:      os.Getenv("AS400_DSN"),
		Host:     os.Getenv("AS400_HOST"),
		User:     os.Getenv("AS400_USER"),
		Password: os.Getenv("AS400_PASSWORD"),
		Library:  getEnvDefault("AS400_LIBRARY", "QGPL"),
	}

	if config.DSN == "" && config.Host == "" {
		return nil, fmt.Errorf("AS400_DSN or AS400_HOST is required")
	}

	return NewAS400Client(config)
}

// FetchProducts は商品マスタからデータを取得する
func (c *AS400Client) FetchProducts(tableName string, limit int) ([]Product, error) {
	// B2BDEMOLIB.SHNMST テーブルのカラムマッピング:
	// SHSHCD → Code (商品コード)
	// SHSHNM → Name (商品名)
	// SHSHCG → Category (カテゴリコード)
	// SHMEMO → Description (メモ/説明)
	// TRIM()とCOALESCE()を使用してODBCドライバのNULL/可変長文字列問題を回避
	query := fmt.Sprintf(`
		SELECT
			COALESCE(TRIM(SHSHCD), '') AS SHSHCD,
			COALESCE(TRIM(SHSHNM), '') AS SHSHNM,
			COALESCE(TRIM(SHSHCG), '') AS SHSHCG,
			COALESCE(TRIM(SHMEMO), '') AS SHMEMO
		FROM %s
		FETCH FIRST %d ROWS ONLY
	`, tableName, limit)

	rows, err := c.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("failed to query AS/400: %w", err)
	}
	defer rows.Close()

	var products []Product
	for rows.Next() {
		var code, name, category, memo string

		err := rows.Scan(&code, &name, &category, &memo)
		if err != nil {
			log.Printf("[AS400] Row scan error: %v", err)
			continue
		}

		p := Product{
			Code:        trimString(code),
			Name:        trimString(name),
			Category:    trimString(category),
			Description: trimString(memo),
		}

		products = append(products, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration error: %w", err)
	}

	log.Printf("[AS400] %d件の商品データを取得しました", len(products))
	return products, nil
}

// FetchProductByCode は商品コードで商品を取得する
func (c *AS400Client) FetchProductByCode(tableName, code string) (*Product, error) {
	query := fmt.Sprintf(`
		SELECT
			COALESCE(TRIM(SHSHCD), '') AS SHSHCD,
			COALESCE(TRIM(SHSHNM), '') AS SHSHNM,
			COALESCE(TRIM(SHSHCG), '') AS SHSHCG,
			COALESCE(TRIM(SHMEMO), '') AS SHMEMO
		FROM %s
		WHERE SHSHCD = ?
	`, tableName)

	var pCode, pName, pCategory, pMemo string

	err := c.db.QueryRow(query, code).Scan(&pCode, &pName, &pCategory, &pMemo)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to fetch product: %w", err)
	}

	p := &Product{
		Code:        trimString(pCode),
		Name:        trimString(pName),
		Category:    trimString(pCategory),
		Description: trimString(pMemo),
	}

	return p, nil
}

// FetchProductsByCodes は複数の商品コードで商品を取得する
func (c *AS400Client) FetchProductsByCodes(tableName string, codes []string) ([]Product, error) {
	if len(codes) == 0 {
		return []Product{}, nil
	}

	// IN句用のプレースホルダー生成
	placeholders := ""
	args := make([]interface{}, len(codes))
	for i, code := range codes {
		if i > 0 {
			placeholders += ", "
		}
		placeholders += "?"
		args[i] = code
	}

	query := fmt.Sprintf(`
		SELECT
			COALESCE(TRIM(SHSHCD), '') AS SHSHCD,
			COALESCE(TRIM(SHSHNM), '') AS SHSHNM,
			COALESCE(TRIM(SHSHCG), '') AS SHSHCG,
			COALESCE(TRIM(SHMEMO), '') AS SHMEMO
		FROM %s
		WHERE SHSHCD IN (%s)
	`, tableName, placeholders)

	rows, err := c.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query AS/400: %w", err)
	}
	defer rows.Close()

	var products []Product
	for rows.Next() {
		var code, name, category, memo string

		err := rows.Scan(&code, &name, &category, &memo)
		if err != nil {
			continue
		}

		p := Product{
			Code:        trimString(code),
			Name:        trimString(name),
			Category:    trimString(category),
			Description: trimString(memo),
		}

		products = append(products, p)
	}

	return products, nil
}

// Close は接続を閉じる
func (c *AS400Client) Close() error {
	return c.db.Close()
}

func getEnvDefault(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}

// trimString は文字列の前後の空白を除去し、必要に応じてSJIS→UTF-8変換する
func trimString(s string) string {
	s = strings.TrimSpace(s)
	// UTF-8として有効かチェック
	if isValidUTF8(s) {
		return s
	}
	// SJIS→UTF-8変換を試みる
	converted, err := sjisToUTF8(s)
	if err != nil {
		log.Printf("[AS400] 文字コード変換エラー: %v", err)
		// 変換失敗時は無効なバイトを除去
		return strings.ToValidUTF8(s, "")
	}
	return converted
}

// isValidUTF8 は文字列が有効なUTF-8かチェックする
func isValidUTF8(s string) bool {
	return strings.ToValidUTF8(s, "\uFFFD") == s
}

// sjisToUTF8 はShift_JIS文字列をUTF-8に変換する
func sjisToUTF8(s string) (string, error) {
	reader := transform.NewReader(bytes.NewReader([]byte(s)), japanese.ShiftJIS.NewDecoder())
	result, err := io.ReadAll(reader)
	if err != nil {
		return "", err
	}
	return string(result), nil
}
