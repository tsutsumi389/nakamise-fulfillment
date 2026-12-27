// Package rpc は、APIの要求と返答を業務の言葉に置き換える。
package rpc

import (
	"context"
	"errors"
	"uuid"

	"connectrpc.com/connect"
	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"

	"github.com/tsutsumi389/nakamise-fulfillment/internal/adapter/convert"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/domain"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/usecase"
)

// Handler は FulfillmentService の実装。
type Handler struct {
	Ship    usecase.Ship
	Stop    usecase.Stop
	Inspect usecase.Inspect
}

func (h *Handler) GetShipment(ctx context.Context, req *connect.Request[fulfillmentv1.GetShipmentRequest]) (*connect.Response[fulfillmentv1.GetShipmentResponse], error) {
	if err := requireIDs(req.Msg.GetSellerOrderId()); err != nil {
		return nil, err
	}
	s, err := h.Ship.Get(ctx, req.Msg.GetShopId(), req.Msg.GetSellerOrderId())
	if err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&fulfillmentv1.GetShipmentResponse{Shipment: convert.Shipment(s)}), nil
}

func (h *Handler) StartPacking(ctx context.Context, req *connect.Request[fulfillmentv1.StartPackingRequest]) (*connect.Response[fulfillmentv1.StartPackingResponse], error) {
	if err := requireIDs(req.Msg.GetSellerOrderId()); err != nil {
		return nil, err
	}
	s, err := h.Ship.StartPacking(ctx, req.Msg.GetShopId(), req.Msg.GetSellerOrderId())
	if err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&fulfillmentv1.StartPackingResponse{Shipment: convert.Shipment(s)}), nil
}

func (h *Handler) ShipShipment(ctx context.Context, req *connect.Request[fulfillmentv1.ShipShipmentRequest]) (*connect.Response[fulfillmentv1.ShipShipmentResponse], error) {
	m := req.Msg
	if err := requireIDs(m.GetSellerOrderId()); err != nil {
		return nil, err
	}
	s, err := h.Ship.Ship(ctx, m.GetShopId(), m.GetSellerOrderId(), convert.Carrier(m.GetCarrier()), m.GetTrackingNumber())
	if err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&fulfillmentv1.ShipShipmentResponse{Shipment: convert.Shipment(s)}), nil
}

func (h *Handler) CorrectTracking(ctx context.Context, req *connect.Request[fulfillmentv1.CorrectTrackingRequest]) (*connect.Response[fulfillmentv1.CorrectTrackingResponse], error) {
	m := req.Msg
	if err := requireIDs(m.GetSellerOrderId()); err != nil {
		return nil, err
	}
	s, err := h.Ship.CorrectTracking(ctx, m.GetShopId(), m.GetSellerOrderId(), convert.Carrier(m.GetCarrier()), m.GetTrackingNumber())
	if err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&fulfillmentv1.CorrectTrackingResponse{Shipment: convert.Shipment(s)}), nil
}

func (h *Handler) MarkDelivered(ctx context.Context, req *connect.Request[fulfillmentv1.MarkDeliveredRequest]) (*connect.Response[fulfillmentv1.MarkDeliveredResponse], error) {
	if err := requireIDs(req.Msg.GetSellerOrderId()); err != nil {
		return nil, err
	}
	s, err := h.Ship.Deliver(ctx, req.Msg.GetShopId(), req.Msg.GetSellerOrderId())
	if err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&fulfillmentv1.MarkDeliveredResponse{Shipment: convert.Shipment(s)}), nil
}

func (h *Handler) InspectReturn(ctx context.Context, req *connect.Request[fulfillmentv1.InspectReturnRequest]) (*connect.Response[fulfillmentv1.InspectReturnResponse], error) {
	m := req.Msg
	if err := requireIDs(m.GetReturnId()); err != nil {
		return nil, err
	}
	var lines []domain.ReturnLine
	for _, l := range m.GetLines() {
		lines = append(lines, domain.ReturnLine{SKUID: l.GetSkuId(), Accepted: l.GetAcceptedQuantity(), Restock: l.GetRestockQuantity()})
	}
	if err := h.Inspect.Do(ctx, m.GetShopId(), m.GetReturnId(), lines, m.GetNote()); err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&fulfillmentv1.InspectReturnResponse{}), nil
}

func (h *Handler) StopShipment(ctx context.Context, req *connect.Request[fulfillmentv1.StopShipmentRequest]) (*connect.Response[fulfillmentv1.StopShipmentResponse], error) {
	m := req.Msg
	if err := requireIDs(m.GetSellerOrderId(), m.GetOrderId()); err != nil {
		return nil, err
	}
	by := convert.StoppedBy(m.GetStoppedBy())
	if m.GetShopId() == "" || by == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("shop_id と stopped_by は必須です"))
	}
	if err := h.Stop.Do(ctx, usecase.StopInput{
		ShopID: m.GetShopId(), OrderID: m.GetOrderId(), SellerOrderID: m.GetSellerOrderId(), By: by, RequestedBy: m.GetRequestedBy(), Reason: m.GetReason(),
	}); err != nil {
		return nil, toError(err)
	}
	return connect.NewResponse(&fulfillmentv1.StopShipmentResponse{}), nil
}

func requireIDs(ids ...string) error {
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("IDの形式が正しくありません"))
		}
	}
	return nil
}

// toError は業務のエラーをAPIのエラーに変える。それ以外はそのまま返し、server が中身を隠す。
func toError(err error) error {
	for code, targets := range map[connect.Code][]error{
		connect.CodeInvalidArgument: {domain.ErrInvalidTracking, domain.ErrInvalidInspection, domain.ErrNoteRequired, domain.ErrNoteTooLong},
		connect.CodeFailedPrecondition: {
			domain.ErrStopped, domain.ErrAlreadyShipped, domain.ErrAlreadyPacking, domain.ErrNotInTransit, domain.ErrInspected,
		},
		connect.CodeNotFound: {domain.ErrShipmentNotFound, domain.ErrReturnNotFound},
	} {
		for _, target := range targets {
			if errors.Is(err, target) {
				return connect.NewError(code, target)
			}
		}
	}
	return err
}
