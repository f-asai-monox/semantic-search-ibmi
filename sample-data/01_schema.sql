-- ============================================================
-- B2BDEMOLIB.SHNMST: 商品マスタ
-- semantic-search-ibmi デモ用のスキーマ定義 (Db2 LUW)
-- ============================================================

CONNECT TO TESTDB;

-- スキーマ (IBM i の "ライブラリ" 相当) を作成
CREATE SCHEMA B2BDEMOLIB;

-- 商品マスタテーブル
CREATE TABLE B2BDEMOLIB.SHNMST (
    SHSHCD  CHAR(13)      NOT NULL,    -- 商品コード
    SHSHNM  VARCHAR(60)   NOT NULL,    -- 商品名
    SHSHCG  CHAR(4)       NOT NULL,    -- カテゴリコード
    SHSHCN  VARCHAR(40)   DEFAULT '',  -- カテゴリ名 (正規化せず冗長保持)
    SHMEMO  VARCHAR(200)  DEFAULT '',  -- メモ/説明
    CONSTRAINT PK_SHNMST PRIMARY KEY (SHSHCD)
);

-- 検索用インデックス
CREATE INDEX B2BDEMOLIB.IDX_SHNMST_CG ON B2BDEMOLIB.SHNMST (SHSHCG);

CONNECT RESET;

