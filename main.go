package main

import (
	"context"
	"log"
	"os"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

func main() {
	// Echo インスタンス作成
	e := echo.New()

	// ミドルウェア設定
	e.Use(middleware.Logger())
	e.Use(middleware.Recover())
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: []string{"*"},
		AllowMethods: []string{echo.GET, echo.POST, echo.PUT, echo.DELETE, echo.OPTIONS},
		AllowHeaders: []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept},
	}))

	// AWS リージョン設定
	region := os.Getenv("AWS_REGION")
	if region == "" {
		region = "ap-northeast-1"
	}

	ctx := context.Background()

	// ベクトルストア初期化（VECTOR_STORE環境変数で切り替え: "s3vectors" or "pgvector"）
	vectorStoreType := os.Getenv("VECTOR_STORE")
	if vectorStoreType == "" {
		vectorStoreType = "s3vectors"
	}

	var db VectorDB
	var err error
	switch vectorStoreType {
	case "s3vectors":
		db, err = NewVectorStore(ctx, region)
		if err != nil {
			log.Fatalf("S3 Vectors接続に失敗しました: %v", err)
		}
	case "pgvector":
		db, err = NewDatabase()
		if err != nil {
			log.Fatalf("PostgreSQL接続に失敗しました: %v", err)
		}
	default:
		log.Fatalf("不明なVECTOR_STORE: %s (s3vectors または pgvector を指定してください)", vectorStoreType)
	}
	defer db.Close()

	// スキーマ初期化
	if err := db.InitSchema(ctx); err != nil {
		log.Fatalf("スキーマ初期化に失敗しました: %v", err)
	}

	cohereClient, err := NewCohereClient(ctx, region)
	if err != nil {
		log.Printf("Warning: Cohereクライアントの初期化に失敗しました: %v", err)
		log.Println("セマンティック検索機能は利用できません")
		cohereClient = nil
	} else {
		log.Println("Cohereクライアントを初期化しました")
	}

	// AS/400クライアント初期化（オプション）
	var as400Client *AS400Client
	var syncService *SyncService

	if os.Getenv("AS400_HOST") != "" || os.Getenv("AS400_DSN") != "" {
		as400Client, err = NewAS400ClientFromEnv()
		if err != nil {
			log.Printf("Warning: AS/400クライアントの初期化に失敗しました: %v", err)
			log.Println("AS/400同期機能は利用できません")
		} else {
			log.Println("AS/400クライアントを初期化しました")
			defer as400Client.Close()

			// 同期サービス作成
			tableName := os.Getenv("AS400_TABLE")
			if tableName == "" {
				tableName = "SHOHIN" // デフォルトテーブル名
			}
			syncService = NewSyncService(as400Client, db, cohereClient, tableName)
			log.Printf("同期サービスを初期化しました (テーブル: %s)", tableName)
		}
	} else {
		log.Println("AS/400接続情報が設定されていません")
	}

	// ハンドラー作成
	handler := NewAppHandler(cohereClient, db, syncService, vectorStoreType)

	// 静的ファイル配信
	e.Static("/static", "static")
	e.File("/", "static/index.html")

	// API エンドポイント
	api := e.Group("/api")

	// 商品関連
	api.GET("/products", handler.GetProducts)
	api.GET("/stats", handler.GetStats)
	api.GET("/categories", handler.GetCategories)

	// 検索
	api.POST("/search/compare", handler.CompareSearch)

	// AS/400同期
	api.POST("/sync", handler.SyncFromAS400)
	api.GET("/sync/status", handler.SyncStatus)

	// ポート設定
	port := os.Getenv("PORT")
	if port == "" {
		port = "8090"
	}

	log.Printf("========================================")
	log.Printf("IBM i (AS/400) 商品マスター セマンティック検索デモ")
	log.Printf("========================================")
	log.Printf("サーバー起動: http://localhost:%s", port)
	log.Printf("AWS Region: %s", region)
	log.Printf("Cohere Model: cohere.embed-multilingual-v3")
	log.Printf("Vector Store: %s", vectorStoreType)
	if as400Client != nil {
		log.Printf("AS/400: 接続済み")
	} else {
		log.Printf("AS/400: 未接続（サンプルデータモード）")
	}
	log.Printf("========================================")

	e.Logger.Fatal(e.Start(":" + port))
}
