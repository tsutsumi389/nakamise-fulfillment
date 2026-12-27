package usecase

import (
	"context"

	"github.com/tsutsumi389/nakamise-service-kit/authn"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
)

// Stop は、取り消される店舗別注文の発送を止める。order だけが使う。
type Stop struct{ Store Store }

type StopInput struct {
	ShopID, OrderID, SellerOrderID string
	By                             domain.StoppedBy
	RequestedBy, Reason            string
}

func (u Stop) Do(ctx context.Context, in StopInput) error {
	if err := authn.RequireKind(ctx, authn.KindService); err != nil {
		return err
	}
	return u.Store.InTx(ctx, func(tx Tx) error {
		// 注文の知らせがまだ届いていなくても止められるよう、先に作る。後から届いた知らせは無視される。
		if err := tx.AddShipment(ctx, &domain.Shipment{SellerOrderID: in.SellerOrderID, OrderID: in.OrderID, ShopID: in.ShopID, Status: domain.Waiting}); err != nil {
			return err
		}
		s, err := tx.LockShipment(ctx, in.ShopID, in.SellerOrderID)
		if err != nil {
			return err
		}
		changed, err := s.Stop(in.By)
		if err != nil || !changed {
			return err
		}
		if err := tx.SaveShipment(ctx, s); err != nil {
			return err
		}
		if err := tx.Audit(ctx, in.ShopID, "shipment.stop", in.SellerOrderID, map[string]any{"stopped_by": in.By, "requested_by": in.RequestedBy}); err != nil {
			return err
		}
		return tx.Publish(ctx, StoppedEvent{Shipment: s, By: in.By, RequestedBy: in.RequestedBy, Reason: in.Reason})
	})
}
