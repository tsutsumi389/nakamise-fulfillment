-- 店舗が使う問い合わせは、必ず shop_id で絞る。

-- 注文の知らせより先に止めた発送は、そのまま残す。
-- name: InsertShipment :exec
INSERT INTO shipments (seller_order_id, order_id, shop_id, reservation_id, status) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (seller_order_id) DO NOTHING;

-- name: GetShipment :one
SELECT * FROM shipments WHERE shop_id = $1 AND seller_order_id = $2;

-- name: LockShipment :one
SELECT * FROM shipments WHERE shop_id = $1 AND seller_order_id = $2 FOR UPDATE;

-- name: LockOverdueShipment :one
SELECT * FROM shipments WHERE status = 'shipped' AND shipped_at <= sqlc.arg(shipped_before)::timestamptz
ORDER BY shipped_at LIMIT 1 FOR UPDATE SKIP LOCKED;

-- name: SaveShipment :exec
UPDATE shipments SET status = $2, carrier = $3, tracking_number = $4, shipped_at = $5, delivered_at = $6, updated_at = now()
WHERE seller_order_id = $1;

-- name: InsertReturn :exec
INSERT INTO returns (id, seller_order_id, order_id, shop_id) VALUES ($1, $2, $3, $4) ON CONFLICT (id) DO NOTHING;

-- name: InsertReturnLine :exec
INSERT INTO return_lines (return_id, sku_id, quantity) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING;

-- name: LockReturn :one
SELECT * FROM returns WHERE shop_id = $1 AND id = $2 FOR UPDATE;

-- name: ListReturnLines :many
SELECT * FROM return_lines WHERE return_id = $1 ORDER BY sku_id;

-- name: SaveReturn :exec
UPDATE returns SET note = $2, inspected_at = $3 WHERE id = $1;

-- name: SaveReturnLine :exec
UPDATE return_lines SET accepted = $3, restock = $4 WHERE return_id = $1 AND sku_id = $2;
