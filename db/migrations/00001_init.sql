-- +goose Up
-- 店舗別注文1つにつき1件。届け先は持たず、order に任せる。
CREATE TABLE shipments (
    seller_order_id     uuid PRIMARY KEY,
    order_id            uuid NOT NULL,
    shop_id             text NOT NULL,
    -- 注文の知らせより先に止めたときは空
    reservation_id      text NOT NULL,
    status              text NOT NULL CHECK (status IN ('waiting', 'packing', 'shipped', 'delivered', 'stopped')),
    carrier             text NOT NULL DEFAULT '',
    tracking_number     text NOT NULL DEFAULT '',
    shipped_at          timestamptz,
    delivered_at        timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT shipments_shipped CHECK ((status IN ('shipped', 'delivered')) = (shipped_at IS NOT NULL)),
    CONSTRAINT shipments_delivered CHECK ((status = 'delivered') = (delivered_at IS NOT NULL))
);
CREATE INDEX shipments_in_transit ON shipments (shipped_at) WHERE status = 'shipped';

-- 承認された返品と、その検品の結果。
CREATE TABLE returns (
    id              uuid PRIMARY KEY,
    seller_order_id uuid NOT NULL,
    order_id        uuid NOT NULL,
    shop_id         text NOT NULL,
    note            text NOT NULL DEFAULT '',
    inspected_at    timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE return_lines (
    return_id uuid NOT NULL REFERENCES returns,
    sku_id    uuid NOT NULL,
    quantity  bigint NOT NULL CHECK (quantity > 0),
    accepted  bigint NOT NULL DEFAULT 0,
    restock   bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (return_id, sku_id),
    -- 業務ルールの誤りがあっても、返された数より多く返金や在庫に回さない
    CONSTRAINT return_lines_within CHECK (accepted BETWEEN 0 AND quantity AND restock BETWEEN 0 AND accepted)
);

-- +goose Down
DROP TABLE return_lines, returns, shipments;
