package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	_ "github.com/lib/pq"
	"github.com/pgvector/pgvector-go"
)

// Database はPostgreSQL接続を管理する構造体
type Database struct {
	db *sql.DB
}

// NewDatabase は新しいDatabase接続を作成する
func NewDatabase() (*Database, error) {
	// 環境変数から接続情報を取得
	host := getEnv("DB_HOST", "postgres")
	port := getEnv("DB_PORT", "5432")
	user := getEnv("DB_USER", "vector_user")
	password := getEnv("DB_PASSWORD", "vector123")
	dbname := getEnv("DB_NAME", "vector_db")

	connStr := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		host, port, user, password, dbname,
	)

	db, err := sql.Open("postgres", connStr)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// 接続テスト
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	log.Printf("[Database] PostgreSQLに接続しました (%s:%s/%s)", host, port, dbname)

	return &Database{db: db}, nil
}

// InitSchema はテーブルを作成する
func (d *Database) InitSchema(ctx context.Context) error {
	// pgvector拡張を有効化
	_, err := d.db.ExecContext(ctx, `CREATE EXTENSION IF NOT EXISTS vector`)
	if err != nil {
		log.Printf("[Database] Warning: pgvector extension: %v", err)
	}

	// product_vectorsテーブル作成（CODEとベクトルのみ）
	schema := `
	CREATE TABLE IF NOT EXISTS product_vectors (
		id SERIAL PRIMARY KEY,
		code VARCHAR(50) NOT NULL UNIQUE,
		name_vector vector(1024) NOT NULL,
		created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_product_vectors_code ON product_vectors(code);
	`

	_, err = d.db.ExecContext(ctx, schema)
	if err != nil {
		return fmt.Errorf("failed to create schema: %w", err)
	}

	// HNSWインデックス作成（高速なベクトル検索用）
	_, err = d.db.ExecContext(ctx, `
		CREATE INDEX IF NOT EXISTS idx_product_vectors_hnsw
		ON product_vectors
		USING hnsw (name_vector vector_cosine_ops)
	`)
	if err != nil {
		log.Printf("[Database] Warning: HNSW index creation: %v", err)
	}

	log.Println("[Database] スキーマを初期化しました")
	return nil
}

// UpsertProductVector は商品コードとベクトルを挿入または更新する
func (d *Database) UpsertProductVector(ctx context.Context, code string, vector []float32) error {
	query := `
		INSERT INTO product_vectors (code, name_vector)
		VALUES ($1, $2)
		ON CONFLICT (code) DO UPDATE SET
			name_vector = EXCLUDED.name_vector
	`

	_, err := d.db.ExecContext(ctx, query, code, pgvector.NewVector(vector))
	return err
}

// UpsertProductVectors は複数の商品コードとベクトルを一括挿入する
// metadatas は VectorDB インターフェース整合のために受け取るが、pgvector実装では未使用。
func (d *Database) UpsertProductVectors(ctx context.Context, codes []string, vectors [][]float32, metadatas []map[string]any) error {
	if len(codes) != len(vectors) {
		return fmt.Errorf("codes and vectors length mismatch")
	}

	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO product_vectors (code, name_vector)
		VALUES ($1, $2)
		ON CONFLICT (code) DO UPDATE SET
			name_vector = EXCLUDED.name_vector
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for i, code := range codes {
		_, err := stmt.ExecContext(ctx, code, pgvector.NewVector(vectors[i]))
		if err != nil {
			return err
		}
	}

	return tx.Commit()
}

// GetAllCodes は全商品コードを取得する
func (d *Database) GetAllCodes(ctx context.Context) ([]string, error) {
	query := `SELECT code FROM product_vectors ORDER BY code`

	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var codes []string
	for rows.Next() {
		var code string
		err := rows.Scan(&code)
		if err != nil {
			return nil, err
		}
		codes = append(codes, code)
	}

	return codes, nil
}

// SemanticSearch はベクトル類似度検索を実行し、商品コードと類似度を返す
// filter は VectorDB インターフェース整合のために受け取るが、pgvector実装では未使用。
// pgvectorでメタデータフィルタを行う場合は別途カラムを追加して WHERE 句で絞り込む必要があるが、
// 本プロジェクトでは S3 Vectors 側でフィルタを行うためここでは未実装。
func (d *Database) SemanticSearch(ctx context.Context, queryVector []float32, filter map[string]any, limit int) ([]CodeWithScore, error) {
	_ = filter // 未使用（pgvector実装ではメタデータフィルタ非対応）
	query := `
		SELECT code, 1 - (name_vector <=> $1) as similarity
		FROM product_vectors
		ORDER BY name_vector <=> $1
		LIMIT $2
	`

	rows, err := d.db.QueryContext(ctx, query, pgvector.NewVector(queryVector), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []CodeWithScore
	for rows.Next() {
		var code string
		var similarity float64
		err := rows.Scan(&code, &similarity)
		if err != nil {
			return nil, err
		}
		results = append(results, CodeWithScore{
			Code:  code,
			Score: similarity,
		})
	}

	return results, nil
}

// GetStats は統計情報を取得する
func (d *Database) GetStats(ctx context.Context) (total int, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM product_vectors`).Scan(&total)
	return
}

// Close はデータベース接続を閉じる
func (d *Database) Close() error {
	return d.db.Close()
}

