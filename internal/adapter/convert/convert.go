// Package convert は、業務の言葉をAPIとイベントの形に置き換える。
package convert

import (
	"time"

	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
)

var status = map[domain.Status]fulfillmentv1.ShipmentStatus{
	domain.Waiting:   fulfillmentv1.ShipmentStatus_SHIPMENT_STATUS_WAITING,
	domain.Packing:   fulfillmentv1.ShipmentStatus_SHIPMENT_STATUS_PACKING,
	domain.Shipped:   fulfillmentv1.ShipmentStatus_SHIPMENT_STATUS_SHIPPED,
	domain.Delivered: fulfillmentv1.ShipmentStatus_SHIPMENT_STATUS_DELIVERED,
	domain.Stopped:   fulfillmentv1.ShipmentStatus_SHIPMENT_STATUS_STOPPED,
}

var carriers = map[domain.Carrier]fulfillmentv1.Carrier{
	domain.Yamato:    fulfillmentv1.Carrier_CARRIER_YAMATO,
	domain.Sagawa:    fulfillmentv1.Carrier_CARRIER_SAGAWA,
	domain.JapanPost: fulfillmentv1.Carrier_CARRIER_JAPAN_POST,
	domain.Other:     fulfillmentv1.Carrier_CARRIER_OTHER,
}

// Carrier は、知らない運送会社なら空を返す。
func Carrier(c fulfillmentv1.Carrier) domain.Carrier { return find(carriers, c) }

var stoppedBy = map[domain.StoppedBy]fulfillmentv1.StoppedBy{
	domain.ByBuyer: fulfillmentv1.StoppedBy_STOPPED_BY_BUYER,
	domain.ByShop:  fulfillmentv1.StoppedBy_STOPPED_BY_SHOP,
	domain.ByStaff: fulfillmentv1.StoppedBy_STOPPED_BY_STAFF,
}

func StoppedBy(b fulfillmentv1.StoppedBy) domain.StoppedBy { return find(stoppedBy, b) }

func StoppedByProto(b domain.StoppedBy) fulfillmentv1.StoppedBy { return stoppedBy[b] }

func find[K, V comparable](m map[K]V, want V) (key K) {
	for k, v := range m {
		if v == want {
			return k
		}
	}
	return key
}

func Shipment(s *domain.Shipment) *fulfillmentv1.Shipment {
	return &fulfillmentv1.Shipment{
		SellerOrderId: s.SellerOrderID, ShopId: s.ShopID, OrderId: s.OrderID, Status: status[s.Status],
		Tracking: Tracking(s.Tracking), ShippedAt: timestamp(s.ShippedAt), DeliveredAt: timestamp(s.DeliveredAt),
	}
}

func Tracking(t domain.Tracking) *fulfillmentv1.Tracking {
	if t.Carrier == "" {
		return nil
	}
	return &fulfillmentv1.Tracking{Carrier: carriers[t.Carrier], Number: t.Number, Url: t.URL()}
}

func timestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
