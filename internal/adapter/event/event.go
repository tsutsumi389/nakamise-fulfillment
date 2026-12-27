// Package event は、order のイベントを受けて、発送と検品の予定を作る。
package event

import (
	"context"

	"github.com/jackc/pgx/v5"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	"github.com/tsutsumi389/nakamise-service-kit/event"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/adapter/postgres"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
)

// Subscribe は、注文の成立と、返品の承認を受ける処理を登録する。
func Subscribe(s *event.Subscriber, store *postgres.Store) {
	event.On(s, func(ctx context.Context, tx pgx.Tx, _ event.Meta, e *orderv1.OrderConfirmed) error {
		for _, so := range e.GetSellerOrders() {
			if err := store.WithTx(tx).AddShipment(ctx, &domain.Shipment{
				SellerOrderID: so.GetId(), OrderID: e.GetOrderId(), ShopID: so.GetShopId(), ReservationID: e.GetReservationId(), Status: domain.Waiting,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	// 取消の前には必ず発送を止めているので、ふつうは何も変わらない。
	// このサービスを後から加えたときに、取り消し済みの注文を発送待ちにしないために受ける。
	event.On(s, func(ctx context.Context, tx pgx.Tx, m event.Meta, e *orderv1.SellerOrderCanceled) error {
		t := store.WithTx(tx)
		if err := t.AddShipment(ctx, &domain.Shipment{SellerOrderID: e.GetSellerOrderId(), OrderID: e.GetOrderId(), ShopID: m.ShopID, Status: domain.Stopped}); err != nil {
			return err
		}
		shipment, err := t.LockShipment(ctx, m.ShopID, e.GetSellerOrderId())
		if err != nil {
			return err
		}
		if changed, err := shipment.Stop(domain.ByShop); err != nil || !changed {
			return err
		}
		return t.SaveShipment(ctx, shipment)
	})
	event.On(s, func(ctx context.Context, tx pgx.Tx, m event.Meta, e *orderv1.ReturnApproved) error {
		r := &domain.Return{ID: e.GetReturnId(), SellerOrderID: e.GetSellerOrderId(), OrderID: e.GetOrderId(), ShopID: m.ShopID}
		for _, l := range e.GetLines() {
			r.Lines = append(r.Lines, domain.ReturnLine{SKUID: l.GetSkuId(), Quantity: l.GetQuantity()})
		}
		return store.WithTx(tx).AddReturn(ctx, r)
	})
}
