// Package postgres は発送と返品を PostgreSQL に保存する。
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"
	"github.com/tsutsumi389/nakamise-service-kit/audit"
	"github.com/tsutsumi389/nakamise-service-kit/event"
	kitpg "github.com/tsutsumi389/nakamise-service-kit/postgres"
	"google.golang.org/protobuf/proto"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/adapter/convert"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/adapter/postgres/sqlcgen"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/usecase"
)

// Store は usecase.Store の実装。
type Store struct {
	pool   *pgxpool.Pool
	outbox *event.Outbox
}

func NewStore(pool *pgxpool.Pool, outbox *event.Outbox) *Store {
	return &Store{pool: pool, outbox: outbox}
}

func (s *Store) InTx(ctx context.Context, fn func(usecase.Tx) error) error {
	return kitpg.InTx(ctx, s.pool, func(tx pgx.Tx) error { return fn(s.WithTx(tx)) })
}

// WithTx は、すでに始まっているトランザクションの中で使う usecase.Tx を返す。
func (s *Store) WithTx(tx pgx.Tx) usecase.Tx {
	return &txStore{tx: tx, q: sqlcgen.New(tx), outbox: s.outbox}
}

func (s *Store) GetShipment(ctx context.Context, shopID, sellerOrderID string) (*domain.Shipment, error) {
	row, err := sqlcgen.New(s.pool).GetShipment(ctx, sqlcgen.GetShipmentParams{ShopID: shopID, SellerOrderID: sellerOrderID})
	return shipment(row, err)
}

type txStore struct {
	tx     pgx.Tx
	q      *sqlcgen.Queries
	outbox *event.Outbox
}

func (t *txStore) AddShipment(ctx context.Context, s *domain.Shipment) error {
	return t.q.InsertShipment(ctx, sqlcgen.InsertShipmentParams{
		SellerOrderID: s.SellerOrderID, OrderID: s.OrderID, ShopID: s.ShopID, ReservationID: s.ReservationID, Status: string(s.Status),
	})
}

func (t *txStore) LockShipment(ctx context.Context, shopID, sellerOrderID string) (*domain.Shipment, error) {
	row, err := t.q.LockShipment(ctx, sqlcgen.LockShipmentParams{ShopID: shopID, SellerOrderID: sellerOrderID})
	return shipment(row, err)
}

func (t *txStore) LockOverdue(ctx context.Context, before time.Time) (*domain.Shipment, bool, error) {
	row, err := t.q.LockOverdueShipment(ctx, before)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	s, err := shipment(row, err)
	return s, err == nil, err
}

func (t *txStore) SaveShipment(ctx context.Context, s *domain.Shipment) error {
	return t.q.SaveShipment(ctx, sqlcgen.SaveShipmentParams{
		SellerOrderID: s.SellerOrderID, Status: string(s.Status), Carrier: string(s.Tracking.Carrier), TrackingNumber: s.Tracking.Number,
		ShippedAt: nullable(s.ShippedAt), DeliveredAt: nullable(s.DeliveredAt),
	})
}

func (t *txStore) AddReturn(ctx context.Context, r *domain.Return) error {
	if err := t.q.InsertReturn(ctx, sqlcgen.InsertReturnParams{ID: r.ID, SellerOrderID: r.SellerOrderID, OrderID: r.OrderID, ShopID: r.ShopID}); err != nil {
		return err
	}
	for _, l := range r.Lines {
		if err := t.q.InsertReturnLine(ctx, sqlcgen.InsertReturnLineParams{ReturnID: r.ID, SkuID: l.SKUID, Quantity: l.Quantity}); err != nil {
			return err
		}
	}
	return nil
}

func (t *txStore) LockReturn(ctx context.Context, shopID, id string) (*domain.Return, error) {
	row, err := t.q.LockReturn(ctx, sqlcgen.LockReturnParams{ShopID: shopID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrReturnNotFound
	}
	if err != nil {
		return nil, err
	}
	lines, err := t.q.ListReturnLines(ctx, id)
	if err != nil {
		return nil, err
	}
	r := &domain.Return{
		ID: row.ID, SellerOrderID: row.SellerOrderID, OrderID: row.OrderID, ShopID: row.ShopID, Note: row.Note, InspectedAt: row.InspectedAt.Time,
	}
	for _, l := range lines {
		r.Lines = append(r.Lines, domain.ReturnLine{SKUID: l.SkuID, Quantity: l.Quantity, Accepted: l.Accepted, Restock: l.Restock})
	}
	return r, nil
}

func (t *txStore) SaveReturn(ctx context.Context, r *domain.Return) error {
	if err := t.q.SaveReturn(ctx, sqlcgen.SaveReturnParams{ID: r.ID, Note: r.Note, InspectedAt: nullable(r.InspectedAt)}); err != nil {
		return err
	}
	for _, l := range r.Lines {
		if err := t.q.SaveReturnLine(ctx, sqlcgen.SaveReturnLineParams{ReturnID: r.ID, SkuID: l.SKUID, Accepted: l.Accepted, Restock: l.Restock}); err != nil {
			return err
		}
	}
	return nil
}

func (t *txStore) Publish(ctx context.Context, e usecase.Event) error {
	shopID, m, err := encode(e)
	if err != nil {
		return err
	}
	return t.outbox.Add(ctx, t.tx, shopID, time.Now(), m)
}

func encode(e usecase.Event) (shopID string, m proto.Message, err error) {
	switch e := e.(type) {
	case usecase.PackingStarted:
		s := e.Shipment
		return s.ShopID, &fulfillmentv1.ShipmentPackingStarted{OrderId: s.OrderID, SellerOrderId: s.SellerOrderID}, nil
	case usecase.ShippedEvent:
		s := e.Shipment
		return s.ShopID, &fulfillmentv1.ShipmentShipped{
			OrderId: s.OrderID, SellerOrderId: s.SellerOrderID, ReservationId: s.ReservationID, Tracking: convert.Tracking(s.Tracking),
		}, nil
	case usecase.TrackingCorrected:
		s := e.Shipment
		return s.ShopID, &fulfillmentv1.ShipmentTrackingCorrected{OrderId: s.OrderID, SellerOrderId: s.SellerOrderID, Tracking: convert.Tracking(s.Tracking)}, nil
	case usecase.DeliveredEvent:
		s := e.Shipment
		return s.ShopID, &fulfillmentv1.ShipmentDelivered{OrderId: s.OrderID, SellerOrderId: s.SellerOrderID}, nil
	case usecase.StoppedEvent:
		s := e.Shipment
		return s.ShopID, &fulfillmentv1.ShipmentStopped{
			OrderId: s.OrderID, SellerOrderId: s.SellerOrderID, StoppedBy: convert.StoppedByProto(e.By), RequestedBy: e.RequestedBy, Reason: e.Reason,
		}, nil
	case usecase.Inspected:
		r := e.Return
		m := &fulfillmentv1.ReturnInspected{ReturnId: r.ID, OrderId: r.OrderID, SellerOrderId: r.SellerOrderID, Note: r.Note}
		for _, l := range r.Lines {
			m.Lines = append(m.Lines, &fulfillmentv1.InspectedLine{SkuId: l.SKUID, AcceptedQuantity: l.Accepted, RestockQuantity: l.Restock})
		}
		return r.ShopID, m, nil
	}
	return "", nil, fmt.Errorf("知らせる形が決まっていない出来事です: %T", e)
}

func (t *txStore) Audit(ctx context.Context, shopID, action, target string, detail map[string]any) error {
	return audit.Record(ctx, t.tx, audit.Entry{ShopID: shopID, Action: action, Target: target, Detail: detail})
}

func shipment(r sqlcgen.Shipment, err error) (*domain.Shipment, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrShipmentNotFound
	}
	if err != nil {
		return nil, err
	}
	return &domain.Shipment{
		SellerOrderID: r.SellerOrderID, OrderID: r.OrderID, ShopID: r.ShopID, ReservationID: r.ReservationID, Status: domain.Status(r.Status),
		Tracking: domain.Tracking{Carrier: domain.Carrier(r.Carrier), Number: r.TrackingNumber}, ShippedAt: r.ShippedAt.Time, DeliveredAt: r.DeliveredAt.Time,
	}, nil
}

func nullable(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()} }
