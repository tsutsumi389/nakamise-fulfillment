package main

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"
	"uuid"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	fulfillmentv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1/fulfillmentv1connect"
	orderv1 "github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/order/v1"
	"github.com/tsutsumi389/nakamise-service-kit/app"
	"github.com/tsutsumi389/nakamise-service-kit/authn"
	"github.com/tsutsumi389/nakamise-service-kit/event"
	"github.com/tsutsumi389/nakamise-service-kit/postgres"
	"github.com/tsutsumi389/nakamise-service-kit/testkit"
	"google.golang.org/protobuf/proto"

	"github.com/tsutsumi389/nakamise-fulfillment/db"
	fulfillpg "github.com/tsutsumi389/nakamise-fulfillment/internal/adapter/postgres"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/usecase"
)

type env struct {
	t     *testing.T
	app   *app.App
	url   string
	shop  fulfillmentv1connect.FulfillmentServiceClient // 店舗 a の持ち主
	order fulfillmentv1connect.FulfillmentServiceClient
	got   chan proto.Message // このサービスが出したイベント
	// received は next で受け取った数。
	received int
}

func start(t *testing.T) *env {
	e := &env{t: t, got: make(chan proto.Message, 100)}
	e.app, e.url = testkit.Serve(t, db.Migrations(), setup)
	e.shop = e.as(authn.Principal{Subject: "seller-a", Kind: authn.KindSeller, ShopIDs: []string{"a"}})
	e.order = e.as(authn.Principal{Subject: "order", Kind: authn.KindService})

	sub := event.NewSubscriber("listener", e.app.DB, e.app.JS, e.app.Log)
	listen[*fulfillmentv1.ShipmentPackingStarted](e, sub)
	listen[*fulfillmentv1.ShipmentShipped](e, sub)
	listen[*fulfillmentv1.ShipmentTrackingCorrected](e, sub)
	listen[*fulfillmentv1.ShipmentDelivered](e, sub)
	listen[*fulfillmentv1.ShipmentStopped](e, sub)
	listen[*fulfillmentv1.ReturnInspected](e, sub)
	go func() { _ = sub.Run(t.Context()) }()
	return e
}

func listen[T proto.Message](e *env, sub *event.Subscriber) {
	event.On(sub, func(_ context.Context, _ pgx.Tx, m event.Meta, p T) error {
		if m.ShopID != "a" {
			e.t.Errorf("%T の店舗が %q です", p, m.ShopID)
		}
		e.got <- p
		return nil
	})
}

func (e *env) as(p authn.Principal) fulfillmentv1connect.FulfillmentServiceClient {
	return fulfillmentv1connect.NewFulfillmentServiceClient(http.DefaultClient, e.url, testkit.As(p))
}

func (e *env) publish(shop string, m proto.Message) {
	e.t.Helper()
	if err := postgres.InTx(e.t.Context(), e.app.DB, func(tx pgx.Tx) error {
		return event.NewOutbox("order").Add(e.t.Context(), tx, shop, time.Now(), m)
	}); err != nil {
		e.t.Fatal(err)
	}
}

func next[T proto.Message](e *env) T {
	e.t.Helper()
	select {
	case m := <-e.got:
		e.received++
		got, ok := m.(T)
		if !ok {
			e.t.Fatalf("次のイベントは %T %v です", m, m)
		}
		return got
	case <-time.After(10 * time.Second):
		e.t.Fatal("イベントが届きません")
		panic("届かない")
	}
}

// none は、next で受け取ったほかにイベントが出ていないことを確かめる。
func (e *env) none() {
	e.t.Helper()
	var n int
	if err := e.app.DB.QueryRow(e.t.Context(), `SELECT count(*) FROM kit.outbox WHERE subject LIKE '%fulfillment%'`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	if n != e.received {
		e.t.Fatalf("イベントが %d 件出ました。確かめたのは %d 件です", n, e.received)
	}
}

func newID() string { return uuid.NewV7().String() }

// confirm は注文を成立させ、店舗 a の店舗別注文のIDを返す。
func (e *env) confirm() (orderID, id string) {
	e.t.Helper()
	orderID, id = newID(), newID()
	e.publish("", &orderv1.OrderConfirmed{OrderId: orderID, ReservationId: "r1", SellerOrders: []*orderv1.SellerOrder{
		{Id: id, ShopId: "a"}, {Id: newID(), ShopId: "b"},
	}})
	testkit.Eventually(e.t, "発送の予定", func() bool { return e.status(id) == fulfillmentv1.ShipmentStatus_SHIPMENT_STATUS_WAITING })
	return orderID, id
}

func (e *env) status(id string) fulfillmentv1.ShipmentStatus {
	r, err := e.shop.GetShipment(e.t.Context(), connect.NewRequest(&fulfillmentv1.GetShipmentRequest{ShopId: "a", SellerOrderId: id}))
	if err != nil {
		return 0
	}
	return r.Msg.GetShipment().GetStatus()
}

func (e *env) stop(orderID, id string, by fulfillmentv1.StoppedBy) error {
	_, err := e.order.StopShipment(e.t.Context(), connect.NewRequest(&fulfillmentv1.StopShipmentRequest{
		ShopId: "a", OrderId: orderID, SellerOrderId: id, StoppedBy: by, RequestedBy: "someone", Reason: "欠品",
	}))
	return err
}

func ship(id string, c fulfillmentv1.Carrier, number string) *connect.Request[fulfillmentv1.ShipShipmentRequest] {
	return connect.NewRequest(&fulfillmentv1.ShipShipmentRequest{ShopId: "a", SellerOrderId: id, Carrier: c, TrackingNumber: number})
}

func wantCode(t *testing.T, what string, err error, want connect.Code) {
	t.Helper()
	if err == nil || connect.CodeOf(err) != want {
		t.Fatalf("%s: got %v, want %v", what, err, want)
	}
}

const (
	yamato = fulfillmentv1.Carrier_CARRIER_YAMATO
	sagawa = fulfillmentv1.Carrier_CARRIER_SAGAWA
	buyer  = fulfillmentv1.StoppedBy_STOPPED_BY_BUYER
	byShop = fulfillmentv1.StoppedBy_STOPPED_BY_SHOP
)

// 準備、発送、送り状の訂正、配達までを通す。どの操作も、送り直してもイベントは1回だけ出る。
func TestShipAndDeliver(t *testing.T) {
	e := start(t)
	ctx := t.Context()
	orderID, id := e.confirm()

	for range 2 {
		if _, err := e.shop.StartPacking(ctx, connect.NewRequest(&fulfillmentv1.StartPackingRequest{ShopId: "a", SellerOrderId: id})); err != nil {
			t.Fatal(err)
		}
	}
	if got := next[*fulfillmentv1.ShipmentPackingStarted](e); got.GetSellerOrderId() != id || got.GetOrderId() != orderID {
		t.Fatalf("got %v", got)
	}
	wantCode(t, "準備の後のお客さまからの取消", e.stop(orderID, id, buyer), connect.CodeFailedPrecondition)

	_, err := e.shop.ShipShipment(ctx, ship(id, 0, "1"))
	wantCode(t, "運送会社なし", err, connect.CodeInvalidArgument)
	for range 2 {
		if _, err := e.shop.ShipShipment(ctx, ship(id, yamato, "1234-5678-9012")); err != nil {
			t.Fatal(err)
		}
	}
	if got := next[*fulfillmentv1.ShipmentShipped](e); got.GetReservationId() != "r1" || got.GetTracking().GetNumber() != "123456789012" || got.GetTracking().GetUrl() == "" {
		t.Fatalf("got %v", got)
	}
	_, err = e.shop.ShipShipment(ctx, ship(id, sagawa, "9"))
	wantCode(t, "2回目の発送", err, connect.CodeFailedPrecondition)
	wantCode(t, "発送の後の店舗からの取消", e.stop(orderID, id, byShop), connect.CodeFailedPrecondition)

	r, err := e.shop.CorrectTracking(ctx, connect.NewRequest(&fulfillmentv1.CorrectTrackingRequest{ShopId: "a", SellerOrderId: id, Carrier: sagawa, TrackingNumber: "999"}))
	if err != nil || r.Msg.GetShipment().GetTracking().GetNumber() != "999" {
		t.Fatalf("got %v %v", r, err)
	}
	if got := next[*fulfillmentv1.ShipmentTrackingCorrected](e); got.GetTracking().GetCarrier() != sagawa {
		t.Fatalf("got %v", got)
	}
	for range 2 {
		if _, err := e.shop.MarkDelivered(ctx, connect.NewRequest(&fulfillmentv1.MarkDeliveredRequest{ShopId: "a", SellerOrderId: id})); err != nil {
			t.Fatal(err)
		}
	}
	next[*fulfillmentv1.ShipmentDelivered](e)
	e.none()
}

// 注文の知らせより先に止めても、後から届いた知らせで発送待ちに戻らない。
func TestStopBeforeOrderArrives(t *testing.T) {
	e := start(t)
	orderID, id := newID(), newID()
	for range 2 {
		if err := e.stop(orderID, id, buyer); err != nil {
			t.Fatal(err)
		}
	}
	if got := next[*fulfillmentv1.ShipmentStopped](e); got.GetStoppedBy() != buyer || got.GetRequestedBy() != "someone" || got.GetReason() != "欠品" {
		t.Fatalf("got %v", got)
	}
	e.publish("", &orderv1.OrderConfirmed{OrderId: orderID, SellerOrders: []*orderv1.SellerOrder{{Id: id, ShopId: "a"}}})
	e.confirm() // この注文が届いたなら、前の知らせも処理されている
	if got := e.status(id); got != fulfillmentv1.ShipmentStatus_SHIPMENT_STATUS_STOPPED {
		t.Fatalf("got %v", got)
	}
	_, err := e.shop.ShipShipment(t.Context(), ship(id, yamato, "1"))
	wantCode(t, "止めた注文の発送", err, connect.CodeFailedPrecondition)
	e.none()
}

// 発送と取消が同時に来ても、どちらか一方だけが通る。
func TestShipAndStopRace(t *testing.T) {
	e := start(t)
	for range 10 {
		orderID, id := e.confirm()
		stopped := make(chan error)
		go func() { stopped <- e.stop(orderID, id, buyer) }()
		_, shipErr := e.shop.ShipShipment(t.Context(), ship(id, yamato, "1"))
		if stopErr := <-stopped; (shipErr == nil) == (stopErr == nil) {
			t.Fatalf("発送 %v、取消 %v", shipErr, stopErr)
		}
	}
}

func TestAutoDeliver(t *testing.T) {
	e := start(t)
	_, id := e.confirm()
	_, fresh := e.confirm()
	for _, id := range []string{id, fresh} {
		if _, err := e.shop.ShipShipment(t.Context(), ship(id, yamato, "")); err != nil {
			t.Fatal(err)
		}
		next[*fulfillmentv1.ShipmentShipped](e)
	}
	if _, err := e.app.DB.Exec(t.Context(), `UPDATE shipments SET shipped_at = now() - interval '7 days' WHERE seller_order_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	auto := usecase.AutoDeliver{Store: fulfillpg.NewStore(e.app.DB, event.NewOutbox("test")), Log: e.app.Log}
	if found, err := auto.One(t.Context(), time.Now()); !found || err != nil {
		t.Fatal(found, err)
	}
	if got := next[*fulfillmentv1.ShipmentDelivered](e); got.GetSellerOrderId() != id {
		t.Fatalf("got %v", got)
	}
	if got := e.status(fresh); got != fulfillmentv1.ShipmentStatus_SHIPMENT_STATUS_SHIPPED {
		t.Fatalf("7日たっていない発送が %v です", got)
	}
}

func TestInspectReturn(t *testing.T) {
	e := start(t)
	id, x, y := newID(), newID(), newID()
	inspect := func(c fulfillmentv1connect.FulfillmentServiceClient, note string, lines ...*fulfillmentv1.InspectedLine) error {
		_, err := c.InspectReturn(t.Context(), connect.NewRequest(&fulfillmentv1.InspectReturnRequest{ShopId: "a", ReturnId: id, Note: note, Lines: lines}))
		return err
	}
	lines := []*fulfillmentv1.InspectedLine{{SkuId: x, AcceptedQuantity: 2, RestockQuantity: 1}, {SkuId: y}}
	wantCode(t, "承認の前", inspect(e.shop, "", lines...), connect.CodeNotFound)
	approved := &orderv1.ReturnApproved{ReturnId: id, OrderId: newID(), SellerOrderId: newID(), Lines: []*orderv1.ReturnLine{{SkuId: x, Quantity: 2}, {SkuId: y, Quantity: 1}}}
	e.publish("a", approved)
	e.publish("a", approved)
	testkit.Eventually(t, "検品の予定", func() bool { return connect.CodeOf(inspect(e.shop, "", lines[0])) == connect.CodeInvalidArgument })
	wantCode(t, "説明なし", inspect(e.shop, "", lines...), connect.CodeInvalidArgument)
	wantCode(t, "他の店舗", inspect(e.as(authn.Principal{Subject: "b", Kind: authn.KindSeller, ShopIDs: []string{"b"}}), "", lines...), connect.CodePermissionDenied)
	for range 2 {
		if err := inspect(e.shop, "片方に使った跡がありました", lines...); err != nil {
			t.Fatal(err)
		}
	}
	got := next[*fulfillmentv1.ReturnInspected](e)
	if got.GetReturnId() != id || got.GetNote() == "" || !slices.ContainsFunc(got.GetLines(), func(l *fulfillmentv1.InspectedLine) bool {
		return l.GetSkuId() == x && l.GetAcceptedQuantity() == 2 && l.GetRestockQuantity() == 1
	}) {
		t.Fatalf("got %v", got)
	}
	e.none()
}

func TestOnlyOwnShop(t *testing.T) {
	e := start(t)
	orderID, id := e.confirm()
	b := e.as(authn.Principal{Subject: "b", Kind: authn.KindSeller, ShopIDs: []string{"b"}})
	_, err := b.ShipShipment(t.Context(), ship(id, yamato, "1"))
	wantCode(t, "他の店舗としての発送", err, connect.CodePermissionDenied)
	req := ship(id, yamato, "1")
	req.Msg.ShopId = "b"
	_, err = b.ShipShipment(t.Context(), req)
	wantCode(t, "他の店舗の注文の発送", err, connect.CodeNotFound)
	_, err = e.shop.StopShipment(t.Context(), connect.NewRequest(&fulfillmentv1.StopShipmentRequest{ShopId: "a", OrderId: orderID, SellerOrderId: id, StoppedBy: byShop}))
	wantCode(t, "店舗が直接止める", err, connect.CodePermissionDenied)
	_, err = e.as(authn.Principal{Subject: "m", Kind: authn.KindMember}).GetShipment(t.Context(), connect.NewRequest(&fulfillmentv1.GetShipmentRequest{ShopId: "a", SellerOrderId: id}))
	wantCode(t, "会員の閲覧", err, connect.CodePermissionDenied)
}
