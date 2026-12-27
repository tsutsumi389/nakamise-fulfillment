// Package usecase は、操作と定期処理を1ファイルに1つずつ持つ。
package usecase

import (
	"context"
	"time"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
)

// Store は発送と返品の保存先。実装は adapter/postgres にある。
type Store interface {
	InTx(ctx context.Context, fn func(Tx) error) error
	// GetShipment は、なければ domain.ErrShipmentNotFound を返す。
	GetShipment(ctx context.Context, shopID, sellerOrderID string) (*domain.Shipment, error)
}

// Tx はトランザクションの中でできること。
type Tx interface {
	// AddShipment は、すでにあれば何もしない。
	AddShipment(ctx context.Context, s *domain.Shipment) error
	LockShipment(ctx context.Context, shopID, sellerOrderID string) (*domain.Shipment, error)
	// LockOverdue は、before より前に発送し、配達の登録がないものを1件返す。
	LockOverdue(ctx context.Context, before time.Time) (s *domain.Shipment, found bool, err error)
	SaveShipment(ctx context.Context, s *domain.Shipment) error

	// AddReturn は、すでにあれば何もしない。
	AddReturn(ctx context.Context, r *domain.Return) error
	// LockReturn は、なければ domain.ErrReturnNotFound を返す。
	LockReturn(ctx context.Context, shopID, id string) (*domain.Return, error)
	SaveReturn(ctx context.Context, r *domain.Return) error

	Publish(ctx context.Context, e Event) error
	// Audit は操作を記録する。
	Audit(ctx context.Context, shopID, action, target string, detail map[string]any) error
}

// Event は、他のサービスに知らせる出来事。
type Event any

type (
	PackingStarted    struct{ Shipment *domain.Shipment }
	ShippedEvent      struct{ Shipment *domain.Shipment }
	TrackingCorrected struct{ Shipment *domain.Shipment }
	DeliveredEvent    struct{ Shipment *domain.Shipment }
	StoppedEvent      struct {
		Shipment            *domain.Shipment
		By                  domain.StoppedBy
		RequestedBy, Reason string
	}
	Inspected struct{ Return *domain.Return }
)
