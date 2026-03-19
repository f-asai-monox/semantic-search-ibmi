# IBM i (AS/400) 商品マスター セマンティック検索デモ

AWS Bedrock Cohere を使用した意味ベース検索デモアプリケーションです。
従来のキーワード検索とセマンティック検索（ベクトル検索）を比較できます。

## 概要

このデモは、IBM i (AS/400) の商品マスターデータに対して、以下の2つの検索方式を比較します：

- **キーワード検索（従来方式）**: 文字列の部分一致による検索
- **セマンティック検索（意味ベース）**: ベクトル類似度による意味的な検索

### アーキテクチャ

```
┌─────────────┐     ┌─────────────┐     ┌─────────────────┐
│   Browser   │────▶│  Go Echo    │────▶│  IBM i (AS/400) │
│  (Frontend) │     │   Server    │     │   商品マスター    │
└─────────────┘     └──────┬──────┘     └─────────────────┘
                          │
                    ┌─────┴─────┐
                    ▼           ▼
            ┌───────────┐  ┌───────────────┐
            │ VectorDB   │  │ AWS Bedrock   │
            │ (切り替え)  │  │ Cohere        │
            │            │  │ (ベクトル化)   │
            │ - S3Vectors│  └───────────────┘
            │ - pgvector │
            └───────────┘
```

### データフロー

1. **同期処理**: AS/400から商品データを取得 → Cohereでベクトル化 → ベクトルストアに保存（CODEとベクトルのみ）
2. **セマンティック検索**: クエリをベクトル化 → ベクトルストアで検索 → 商品コードで AS/400から詳細取得
3. **キーワード検索**: AS/400から全データ取得 → メモリ内で部分一致フィルタリング

## 必要条件

- Go 1.24+
- AWS アカウント（Bedrock Cohere + S3 Vectors アクセス権限）
- IBM i Access ODBC Driver（AS/400接続時）
- unixODBC（Linux環境、AS/400接続時）
- PostgreSQL + pgvector（pgvectorモードで使用する場合のみ）

## 環境変数

### ベクトルストア切り替え

| 環境変数 | デフォルト値 | 説明 |
|---------|------------|------|
| `VECTOR_STORE` | `s3vectors` | ベクトルストアの種類（`s3vectors` または `pgvector`） |

### Amazon S3 Vectors 接続（`VECTOR_STORE=s3vectors` の場合）

| 環境変数 | デフォルト値 | 説明 |
|---------|------------|------|
| `S3V_BUCKET_NAME` | - | S3 Vectors バケット名（必須） |
| `S3V_INDEX_NAME` | - | S3 Vectors インデックス名（必須） |

### PostgreSQL 接続（`VECTOR_STORE=pgvector` の場合）

| 環境変数 | デフォルト値 | 説明 |
|---------|------------|------|
| `DB_HOST` | `postgres` | PostgreSQLホスト |
| `DB_PORT` | `5432` | PostgreSQLポート |
| `DB_USER` | `vector_user` | PostgreSQLユーザー |
| `DB_PASSWORD` | `vector123` | PostgreSQLパスワード |
| `DB_NAME` | `vector_db` | PostgreSQLデータベース名 |

### AS/400 接続

| 環境変数 | デフォルト値 | 説明 |
|---------|------------|------|
| `AS400_HOST` | - | AS/400ホスト名またはIPアドレス（必須） |
| `AS400_USER` | - | AS/400ユーザーID（必須） |
| `AS400_PASSWORD` | - | AS/400パスワード（必須） |
| `AS400_LIBRARY` | `B2BDEMOLIB` | AS/400ライブラリ名 |
| `AS400_TABLE` | `B2BDEMOLIB.SHNMST` | AS/400テーブル名（ライブラリ.テーブル形式） |

### AWS Bedrock

| 環境変数 | デフォルト値 | 説明 |
|---------|------------|------|
| `AWS_ACCESS_KEY_ID` | - | AWSアクセスキーID（必須） |
| `AWS_SECRET_ACCESS_KEY` | - | AWSシークレットアクセスキー（必須） |
| `AWS_SESSION_TOKEN` | - | AWSセッショントークン（一時認証の場合） |
| `AWS_REGION` | `ap-northeast-1` | AWSリージョン |

### サーバー設定

| 環境変数 | デフォルト値 | 説明 |
|---------|------------|------|
| `PORT` | `8090` | サーバーポート |

## セットアップ

### Linux環境でのODBC開発ライブラリのインストール

ODBC対応ビルドを行うには、unixODBCの開発ライブラリが必要です。

#### Ubuntu/Debian

```bash
sudo apt-get update
sudo apt-get install -y unixodbc-dev
```

#### RHEL/CentOS/Fedora

```bash
sudo yum install unixODBC-devel
# または
sudo dnf install unixODBC-devel
```

#### Arch Linux

```bash
sudo pacman -S unixodbc
```

### IBM i Access ODBC Driverのインストール

AS/400への接続には、IBM i Access ODBC Driverが必要です。

#### Debian/Ubuntu

```bash
# IBM i Access ODBC Driverをインストール
sudo dpkg -i ext_module/ibm-iaccess-*.deb

# 依存関係を自動解決（odbcinstなどが自動インストールされます）
sudo apt-get install -f
```

#### インストール確認

```bash
# ドライバーがインストールされたか確認
dpkg -L ibm-iaccess | grep -i odbc

# ODBCドライバーの一覧を確認
odbcinst -q -d
```

#### トラブルシューティング

インストーラーは[IBM公式サイト](https://www.ibm.com/support/pages/ibm-i-access-client-solutions)からダウンロードしてください。

> [!NOTE]
> `ext_module`ディレクトリにサンプルの`.deb`ファイルが含まれている場合がありますが、最新版は公式サイトから入手することを推奨します。

## ビルド方法

### ODBC対応ビルド（AS/400接続あり）

```bash
cd blog

# 依存関係のインストール
go mod tidy

# ODBCタグ付きでビルド
go build -tags odbc -o semantic-search-demo .
```

### スタブビルド（AS/400接続なし）

```bash
cd blog
go build -o semantic-search-demo .
```

## 起動方法

### S3 Vectors モード（デフォルト）

```bash
cd blog

VECTOR_STORE=s3vectors \
S3V_BUCKET_NAME=your-vector-bucket \
S3V_INDEX_NAME=your-vector-index \
AS400_HOST=192.168.101.6 \
AS400_USER=your_user \
AS400_PASSWORD=your_password \
AS400_TABLE=B2BDEMOLIB.SHNMST \
AWS_REGION=ap-northeast-1 \
./semantic-search-demo
```

### pgvector モード

```bash
cd blog

VECTOR_STORE=pgvector \
DB_HOST=postgres \
DB_PORT=5432 \
DB_NAME=vector_db \
DB_USER=vector_user \
DB_PASSWORD=vector123 \
AS400_HOST=192.168.101.6 \
AS400_USER=your_user \
AS400_PASSWORD=your_password \
AS400_TABLE=B2BDEMOLIB.SHNMST \
AWS_REGION=ap-northeast-1 \
./semantic-search-demo
```

### 環境変数ファイルを使用する場合

```bash
# .env ファイルを作成（S3 Vectors モードの例）
cat > .env << 'EOF'
VECTOR_STORE=s3vectors
S3V_BUCKET_NAME=your-vector-bucket
S3V_INDEX_NAME=your-vector-index
AS400_HOST=192.168.101.6
AS400_USER=your_user
AS400_PASSWORD=your_password
AS400_TABLE=B2BDEMOLIB.SHNMST
AWS_ACCESS_KEY_ID=your_aws_key
AWS_SECRET_ACCESS_KEY=your_aws_secret
AWS_REGION=ap-northeast-1
EOF

# 環境変数を読み込んで起動
export $(cat .env | xargs) && ./semantic-search-demo
```

## 使用方法

1. ブラウザで http://localhost:8090 を開く
2. 「AS/400から同期（データ取得+ベクトル化）」ボタンをクリック
3. 同期完了後、検索ボックスにキーワードを入力して検索

## API エンドポイント

| メソッド | パス | 説明 |
|---------|------|------|
| `GET` | `/api/products` | AS/400から商品一覧を取得 |
| `GET` | `/api/stats` | 統計情報を取得 |
| `POST` | `/api/search/compare` | キーワード検索とセマンティック検索を比較 |
| `POST` | `/api/sync` | AS/400からデータ同期（取得+ベクトル化） |
| `GET` | `/api/sync/status` | 接続状態を確認 |

### 検索API例

```bash
curl -X POST http://localhost:8090/api/search/compare \
  -H "Content-Type: application/json" \
  -d '{"query": "トルク", "limit": 10}'
```

### 同期API例

```bash
curl -X POST http://localhost:8090/api/sync \
  -H "Content-Type: application/json" \
  -d '{"limit": 1000}'
```

## AS/400 テーブル構造

このデモは以下のテーブル構造を想定しています：

```
テーブル: B2BDEMOLIB.SHNMST

| カラム名 | 説明 | マッピング |
|---------|------|-----------|
| SHSHCD  | 商品コード | code |
| SHSHNM  | 商品名 | name |
| SHSHCG  | カテゴリコード | category |
| SHMEMO  | メモ/説明 | description |
```

テーブル構造が異なる場合は、`as400_client.go` のクエリを修正してください。

## ベクトルストアのスキーマ

### S3 Vectors モード

スキーマは `InitSchema` で自動作成されます（Vector Bucket + Index、1024次元、cosine距離）。

### pgvector モード

```sql
CREATE TABLE product_vectors (
    id SERIAL PRIMARY KEY,
    code VARCHAR(50) NOT NULL UNIQUE,
    name_vector vector(1024) NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_product_vectors_code ON product_vectors(code);
CREATE INDEX idx_product_vectors_hnsw ON product_vectors
    USING hnsw (name_vector vector_cosine_ops);
```

## トラブルシューティング

### ODBC接続エラー

```
IBM i Access ODBC Driver not found
```

IBM i Access ODBC Driverをインストールしてください：

```bash
# Debian/Ubuntu
sudo dpkg -i ibm-iaccess-*.deb
```

### AWS認証エラー

```
no EC2 IMDS role found
```

AWS認証情報を環境変数で設定してください：

```bash
export AWS_ACCESS_KEY_ID=your_key
export AWS_SECRET_ACCESS_KEY=your_secret
```

### PostgreSQL接続エラー（pgvectorモード）

pgvector拡張が有効になっているか確認：

```sql
CREATE EXTENSION IF NOT EXISTS vector;
```

### S3 Vectors接続エラー

`S3V_BUCKET_NAME` と `S3V_INDEX_NAME` が設定されているか確認してください。
また、IAMロール/ユーザーに `s3vectors:*` の権限が必要です。

## 技術スタック

- **Backend**: Go 1.24 + Echo v4
- **Vector Store**: Amazon S3 Vectors（デフォルト）/ PostgreSQL + pgvector（切り替え可能）
- **AI/ML**: AWS Bedrock Cohere (cohere.embed-multilingual-v3)
- **AS/400接続**: IBM i Access ODBC Driver
- **Frontend**: HTML + JavaScript（静的ファイル）
