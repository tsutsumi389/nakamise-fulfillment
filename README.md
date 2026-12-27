# nakamise-fulfillment

店舗別注文の発送と、返品された商品の検品を扱います。

- 注文が成立すると、店舗別注文ごとに発送の予定を1件作ります。
- 発送の状態は、発送待ち、準備中、発送済み、配達済み、中止の5つです。
- 取り消せるかどうかは、ここで決めます。お客さまは準備が始まるまで、店舗と運営は発送するまで取り消せます。order は、取り消す前に `StopShipment` で発送を止めます。
- 発送すると `ShipmentShipped` を出します。inventory が在庫を減らし、notification が送り状の番号を知らせます。
- 配達の登録がないまま7日たつと、配達が済んだものとします。
- 返品は、order で店舗が認めたものを検品します。受け入れた数が返金の、販売できる数が在庫の元になります。

届け先は持ちません。店舗の画面は、order の `GetShopOrder` で届け先を表示します。

## 開発

```sh
export TEST_DATABASE_URL=postgres://postgres:postgres@127.0.0.1:5432/postgres
make check     # 形式、静的検査、テスト
make generate  # db/ を変えたあと
```

## 起動に必要な環境変数

`DATABASE_URL`、`NATS_URL`、`AUTH_ISSUER`、`AUTH_JWKS_URL`、`AUTH_AUDIENCE`。`PORT` の既定は 8080 です。
手元での起動は [nakamise-platform](https://github.com/tsutsumi389/nakamise-platform) を使います。

## 決まり

- テーブルへの問い合わせは、必ず `shop_id` で絞ります。
- 店舗のデータを扱う操作は、最初に `authn.RequireShop` を呼びます。
- 他のサービスのDBは読みません。APIかイベントを使います。
- `db/migrations` の適用済みのファイルは変えず、新しい番号で足します。

## まだないもの

- 1つの店舗別注文を、何回かに分けて送ること。
- 運送会社との連携。送り状の発行と、配達が済んだことの自動での取り込みです。
