// server は fulfillment を起動する。
package main

import (
	"net/http"

	"connectrpc.com/connect"
	"github.com/tsutsumi389/nakamise-contracts/gen/go/nakamise/fulfillment/v1/fulfillmentv1connect"
	"github.com/tsutsumi389/nakamise-service-kit/app"
	kitevent "github.com/tsutsumi389/nakamise-service-kit/event"

	"github.com/tsutsumi389/nakamise-fulfillment/db"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/adapter/event"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/adapter/postgres"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/adapter/rpc"
	"github.com/tsutsumi389/nakamise-fulfillment/internal/usecase"
)

func main() {
	app.Main("fulfillment", db.Migrations(), setup)
}

// setup はAPI、イベントの処理、定期処理を組み立てる。
func setup(a *app.App) error {
	store := postgres.NewStore(a.DB, kitevent.NewOutbox(a.Name))
	h := &rpc.Handler{Ship: usecase.Ship{Store: store}, Stop: usecase.Stop{Store: store}, Inspect: usecase.Inspect{Store: store}}
	a.Server.Handle(func(opts ...connect.HandlerOption) (string, http.Handler) {
		return fulfillmentv1connect.NewFulfillmentServiceHandler(h, opts...)
	})
	sub := kitevent.NewSubscriber(a.Name, a.DB, a.JS, a.Log)
	event.Subscribe(sub, store)
	a.Go(sub.Run)
	a.Go(usecase.AutoDeliver{Store: store, Log: a.Log}.Run)
	return nil
}
