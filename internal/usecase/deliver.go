package usecase

import (
	"context"
	"log/slog"
	"time"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
)

const deliverInterval = time.Minute

// AutoDeliver は、配達の登録がないまま日数が過ぎた発送を、配達が済んだことにする。複数台で動かしてもよい。
type AutoDeliver struct {
	Store Store
	Log   *slog.Logger
}

// Run は ctx が終わるまで動く。
func (u AutoDeliver) Run(ctx context.Context) error {
	for {
		found, err := u.One(ctx, time.Now())
		if err != nil && ctx.Err() == nil {
			u.Log.ErrorContext(ctx, "配達の完了にできませんでした。後でやり直します", "error", err)
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(deliverInterval):
		}
	}
}

// One は、対象があれば1件だけ処理する。
func (u AutoDeliver) One(ctx context.Context, now time.Time) (found bool, err error) {
	err = u.Store.InTx(ctx, func(tx Tx) error {
		var s *domain.Shipment
		if s, found, err = tx.LockOverdue(ctx, domain.OverdueBefore(now)); err != nil || !found {
			return err
		}
		if _, err := s.Deliver(now); err != nil {
			return err
		}
		if err := tx.SaveShipment(ctx, s); err != nil {
			return err
		}
		if err := tx.Audit(ctx, s.ShopID, "shipment.auto_deliver", s.SellerOrderID, nil); err != nil {
			return err
		}
		return tx.Publish(ctx, DeliveredEvent{s})
	})
	return found, err
}
