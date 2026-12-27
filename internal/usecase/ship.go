package usecase

import (
	"context"
	"time"

	"github.com/tsutsumi389/nakamise-service-kit/authn"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
)

// Ship は、店舗が準備を始めてから配達が済むまでの操作。
type Ship struct{ Store Store }

// Get は発送の様子を返す。
func (u Ship) Get(ctx context.Context, shopID, sellerOrderID string) (*domain.Shipment, error) {
	if err := authn.RequireShop(ctx, shopID); err != nil {
		return nil, err
	}
	return u.Store.GetShipment(ctx, shopID, sellerOrderID)
}

// StartPacking は発送の準備を始める。
func (u Ship) StartPacking(ctx context.Context, shopID, id string) (*domain.Shipment, error) {
	return u.change(ctx, shopID, id, "shipment.start_packing", (*domain.Shipment).StartPacking, func(s *domain.Shipment) Event { return PackingStarted{s} })
}

// Ship は発送したことを登録する。
func (u Ship) Ship(ctx context.Context, shopID, id string, c domain.Carrier, number string) (*domain.Shipment, error) {
	t, err := domain.NewTracking(c, number)
	if err != nil {
		return nil, err
	}
	return u.change(ctx, shopID, id, "shipment.ship",
		func(s *domain.Shipment) (bool, error) { return s.Ship(t, time.Now()) }, func(s *domain.Shipment) Event { return ShippedEvent{s} })
}

// CorrectTracking は送り状を直す。
func (u Ship) CorrectTracking(ctx context.Context, shopID, id string, c domain.Carrier, number string) (*domain.Shipment, error) {
	t, err := domain.NewTracking(c, number)
	if err != nil {
		return nil, err
	}
	return u.change(ctx, shopID, id, "shipment.correct_tracking",
		func(s *domain.Shipment) (bool, error) { return s.CorrectTracking(t) }, func(s *domain.Shipment) Event { return TrackingCorrected{s} })
}

// Deliver は配達が済んだことを登録する。
func (u Ship) Deliver(ctx context.Context, shopID, id string) (*domain.Shipment, error) {
	return u.change(ctx, shopID, id, "shipment.deliver",
		func(s *domain.Shipment) (bool, error) { return s.Deliver(time.Now()) }, func(s *domain.Shipment) Event { return DeliveredEvent{s} })
}

func (u Ship) change(ctx context.Context, shopID, id, action string, do func(*domain.Shipment) (bool, error), event func(*domain.Shipment) Event) (s *domain.Shipment, err error) {
	if err := authn.RequireSeller(ctx, shopID); err != nil {
		return nil, err
	}
	err = u.Store.InTx(ctx, func(tx Tx) error {
		if s, err = tx.LockShipment(ctx, shopID, id); err != nil {
			return err
		}
		changed, err := do(s)
		if err != nil || !changed {
			return err
		}
		if err := tx.SaveShipment(ctx, s); err != nil {
			return err
		}
		if err := tx.Audit(ctx, shopID, action, id, map[string]any{"carrier": s.Tracking.Carrier, "tracking_number": s.Tracking.Number}); err != nil {
			return err
		}
		return tx.Publish(ctx, event(s))
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}
