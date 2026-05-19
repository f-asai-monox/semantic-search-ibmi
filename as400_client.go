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
// Mode によって接続方式が変わる:
//   - "ibmi"   (デフォルト): IBM i Access ODBC Driver で IBM i (DB2 for i) に接続
//   - "db2luw":               IBM DB2 ODBC DRIVER で Db2 LUW (Docker等) に接続
type AS400Config struct {
	Mode     string // "ibmi" or "db2luw"
	DSN      string // ODBCデータソース名
	Host     string // ホスト名/IPアドレス
	Port     string // ポート (db2luw用、デフォルト50000)
	User     string // ユーザーID
	Password string // パスワード
	Library  string // ライブラリ名 (ibmi) または DB名 (db2luw)
	Driver   string // ODBCドライバ名のオーバーライド (任意)
}

// NewAS400Client は新しいAS400クライアントを作成する
func NewAS400Client(config *AS400Config) (*AS400Client, error) {
	var connStr string

	switch {
	case config.DSN != "":
		// DSN指定の場合 (モード問わず)
		connStr = fmt.Sprintf("DSN=%s;UID=%s;PWD=%s",
			config.DSN, config.User, config.Password)

	case config.Mode == "db2luw":
		// Db2 LUW (Linux/Unix/Windows) への接続
		driver := config.Driver
		if driver == "" {
			driver = "IBM DB2 ODBC DRIVER"
		}
		port := config.Port
		if port == "" {
			port = "50000"
		}
		connStr = fmt.Sprintf(
			"DRIVER={%s};"+
				"DATABASE=%s;"+
				"HOSTNAME=%s;"+
				"PORT=%s;"+
				"PROTOCOL=TCPIP;"+
				"UID=%s;"+
				"PWD=%s",
			driver, config.Library, config.Host, port, config.User, config.Password)

	default:
		// IBM i Access ODBC Driver (DB2 for i)
		// CCSID=1208 でUTF-8変換、UNICODESQL=1 でUnicodeサポート有効化
		driver := config.Driver
		if driver == "" {
			driver = "IBM i Access ODBC Driver"
		}
		connStr = fmt.Sprintf(
			"DRIVER={%s};"+
				"SYSTEM=%s;"+
				"UID=%s;"+
				"PWD=%s;"+
				"DBQ=%s;"+
				"CMT=0;"+
				"NAM=1;"+
				"CCSID=1208;"+
				"UNICODESQL=1",
			driver, config.Host, config.User, config.Password, config.Library)
	}

	db, err := sql.Open("odbc", connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to open DB2 connection: %w", err)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping DB2: %w", err)
	}

	log.Printf("[AS400] 接続成功: mode=%s host=%s", strOrDefault(config.Mode, "ibmi"), config.Host)

	return &AS400Client{db: db}, nil
}

// NewAS400ClientFromEnv は環境変数からAS400クライアントを作成する
func NewAS400ClientFromEnv() (*AS400Client, error) {
	mode := strings.ToLower(getEnvDefault("AS400_MODE", "ibmi"))

	// db2luw モードでは Library を DB名として扱い、デフォルトは TESTDB
	libraryDefault := "QGPL"
	if mode == "db2luw" {
		libraryDefault = "TESTDB"
	}

	config := &AS400Config{
		Mode:     mode,
		DSN:      os.Getenv("AS400_DSN"),
		Host:     os.Getenv("AS400_HOST"),
		Port:     os.Getenv("AS400_PORT"),
		User:     os.Getenv("AS400_USER"),
		Password: os.Getenv("AS400_PASSWORD"),
		Library:  getEnvDefault("AS400_LIBRARY", libraryDefault),
		Driver:   os.Getenv("AS400_DRIVER"),
	}

	if config.DSN == "" && config.Host == "" {
		return nil, fmt.Errorf("AS400_DSN or AS400_HOST is required")
	}

	return NewAS400Client(config)
}

func strOrDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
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

// SearchProductsByKeyword はDB2 LIKE検索で商品名・説明にキーワードを含む商品を取得する
// category が空でなければ追加でカテゴリのAND条件を付与する
func (c *AS400Client) SearchProductsByKeyword(tableName, keyword, category string, limit int) ([]Product, error) {
	if keyword == "" {
		return []Product{}, nil
	}

	likePattern := "%" + keyword + "%"
	args := []interface{}{likePattern, likePattern}

	categoryClause := ""
	if category != "" {
		categoryClause = " AND TRIM(SHSHCG) = ?"
		args = append(args, category)
	}

	// 商品名(SHSHNM)・メモ(SHMEMO)に対してLIKE検索。マッチ箇所が名前優先になるよう
	// 名前ヒットを上位に並べたいので、SQL側で MATCH_FIELD を計算してORDER BYに利用する。
	query := fmt.Sprintf(`
		SELECT
			COALESCE(TRIM(SHSHCD), '') AS SHSHCD,
			COALESCE(TRIM(SHSHNM), '') AS SHSHNM,
			COALESCE(TRIM(SHSHCG), '') AS SHSHCG,
			COALESCE(TRIM(SHMEMO), '') AS SHMEMO,
			CASE
				WHEN UPPER(COALESCE(SHSHNM, '')) LIKE UPPER(?) THEN 1
				ELSE 2
			END AS MATCH_FIELD
		FROM %s
		WHERE (UPPER(COALESCE(SHSHNM, '')) LIKE UPPER(?) OR UPPER(COALESCE(SHMEMO, '')) LIKE UPPER(?))%s
		ORDER BY MATCH_FIELD, SHSHCD
		FETCH FIRST %d ROWS ONLY
	`, tableName, categoryClause, limit)

	// SELECT句のCASEで使うLIKEパラメータを先頭に追加
	allArgs := append([]interface{}{likePattern}, args...)

	rows, err := c.db.Query(query, allArgs...)
	if err != nil {
		return nil, fmt.Errorf("failed to search products by keyword: %w", err)
	}
	defer rows.Close()

	var products []Product
	for rows.Next() {
		var code, name, cat, memo string
		var matchField int

		if err := rows.Scan(&code, &name, &cat, &memo, &matchField); err != nil {
			log.Printf("[AS400] Row scan error: %v", err)
			continue
		}

		p := Product{
			Code:        trimString(code),
			Name:        trimString(name),
			Category:    trimString(cat),
			Description: trimString(memo),
		}
		products = append(products, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration error: %w", err)
	}

	log.Printf("[AS400] LIKE検索: '%s' (category=%s) → %d件", keyword, category, len(products))
	return products, nil
}

// FetchCategories はSHNMSTテーブルからユニークなカテゴリ一覧（コード+名前）を取得する
func (c *AS400Client) FetchCategories(tableName string) ([]Category, error) {
	query := fmt.Sprintf(`
		SELECT DISTINCT
			COALESCE(TRIM(SHSHCG), '') AS CODE,
			COALESCE(TRIM(SHSHCN), '') AS NAME
		FROM %s
		WHERE SHSHCG IS NOT NULL AND TRIM(SHSHCG) <> ''
		ORDER BY CODE
	`, tableName)

	rows, err := c.db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch categories: %w", err)
	}
	defer rows.Close()

	var categories []Category
	for rows.Next() {
		var code, name string
		if err := rows.Scan(&code, &name); err != nil {
			continue
		}
		code = trimString(code)
		name = trimString(name)
		if code != "" {
			categories = append(categories, Category{Code: code, Name: name})
		}
	}
	return categories, nil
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
