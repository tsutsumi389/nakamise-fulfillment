package usecase

import (
	"context"
	"time"

	"github.com/tsutsumi389/nakamise-service-kit/authn"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
)

// Inspect は、戻ってきた商品を確かめた結果を登録する。
type Inspect struct{ Store Store }

func (u Inspect) Do(ctx context.Context, shopID, returnID string, lines []domain.ReturnLine, note string) error {
	if err := authn.RequireSeller(ctx, shopID); err != nil {
		return err
	}
	return u.Store.InTx(ctx, func(tx Tx) error {
		r, err := tx.LockReturn(ctx, shopID, returnID)
		if err != nil {
			return err
		}
		changed, err := r.Inspect(lines, note, time.Now())
		if err != nil || !changed {
			return err
		}
		if err := tx.SaveReturn(ctx, r); err != nil {
			return err
		}
		if err := tx.Audit(ctx, shopID, "return.inspect", returnID, map[string]any{"lines": r.Lines}); err != nil {
			return err
		}
		return tx.Publish(ctx, Inspected{r})
	})
}
