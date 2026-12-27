package domain

import (
	"errors"
	"testing"
	"time"
)

func TestStop(t *testing.T) {
	for _, c := range []struct {
		status Status
		by     StoppedBy
		want   error
	}{
		{Waiting, ByBuyer, nil},
		{Packing, ByBuyer, ErrAlreadyPacking},
		{Packing, ByShop, nil},
		{Packing, ByStaff, nil},
		{Shipped, ByShop, ErrAlreadyShipped},
		{Delivered, ByStaff, ErrAlreadyShipped},
		{Stopped, ByBuyer, nil},
	} {
		s := &Shipment{Status: c.status}
		if _, err := s.Stop(c.by); !errors.Is(err, c.want) || (err == nil) != (s.Status == Stopped) {
			t.Errorf("%s を %s が止める: got %v %s", c.status, c.by, err, s.Status)
		}
	}
}

func TestStoppedShipmentNeverMoves(t *testing.T) {
	s := &Shipment{Status: Stopped}
	if _, err := s.StartPacking(); !errors.Is(err, ErrStopped) {
		t.Error(err)
	}
	if _, err := s.Ship(Tracking{Carrier: Other}, time.Now()); !errors.Is(err, ErrStopped) {
		t.Error(err)
	}
	if _, err := s.Deliver(time.Now()); !errors.Is(err, ErrNotInTransit) {
		t.Error(err)
	}
}

func TestTracking(t *testing.T) {
	got, err := NewTracking(Yamato, " 1234-5678-9012 ")
	if err != nil || got.Number != "123456789012" || got.URL() != "https://member.kms.kuronekoyamato.co.jp/parcel/detail?pno=123456789012" {
		t.Errorf("got %+v %v", got, err)
	}
	for _, c := range []struct {
		carrier Carrier
		number  string
	}{{"", "1"}, {"unknown", "1"}, {Sagawa, "12&x=1"}, {Sagawa, "１２３"}} {
		if _, err := NewTracking(c.carrier, c.number); !errors.Is(err, ErrInvalidTracking) {
			t.Errorf("%+v を受け付けました", c)
		}
	}
	for _, tr := range []Tracking{{Yamato, ""}, {Other, "123"}} {
		if tr.URL() != "" {
			t.Errorf("%+v のURLは案内できません", tr)
		}
	}
}

func TestInspect(t *testing.T) {
	line := func(sku string, accepted, restock int64) ReturnLine {
		return ReturnLine{SKUID: sku, Accepted: accepted, Restock: restock}
	}
	for name, c := range map[string]struct {
		lines []ReturnLine
		note  string
		want  error
	}{
		"すべて受け入れる":  {[]ReturnLine{line("a", 2, 1), line("b", 1, 0)}, "", nil},
		"一部だけ受け入れる": {[]ReturnLine{line("a", 1, 1), line("b", 0, 0)}, "使った跡がありました", nil},
		"説明がない":     {[]ReturnLine{line("a", 1, 1), line("b", 1, 1)}, " ", ErrNoteRequired},
		"数が多い":      {[]ReturnLine{line("a", 3, 0), line("b", 1, 1)}, "", ErrInvalidInspection},
		"在庫が多い":     {[]ReturnLine{line("a", 1, 2), line("b", 1, 1)}, "x", ErrInvalidInspection},
		"足りない":      {[]ReturnLine{line("a", 2, 2)}, "", ErrInvalidInspection},
		"同じ商品が2回":   {[]ReturnLine{line("a", 2, 2), line("a", 2, 2)}, "", ErrInvalidInspection},
	} {
		r := &Return{Lines: []ReturnLine{{SKUID: "a", Quantity: 2}, {SKUID: "b", Quantity: 1}}}
		if _, err := r.Inspect(c.lines, c.note, time.Now()); !errors.Is(err, c.want) || (err == nil) == r.InspectedAt.IsZero() {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestInspectOnce(t *testing.T) {
	r := &Return{Lines: []ReturnLine{{SKUID: "a", Quantity: 2}}}
	full := []ReturnLine{{SKUID: "a", Accepted: 2}}
	if changed, err := r.Inspect(full, "", time.Now()); !changed || err != nil {
		t.Fatal(changed, err)
	}
	if changed, err := r.Inspect(full, "", time.Now()); changed || err != nil {
		t.Fatal("送り直しで変わりました", err)
	}
	if _, err := r.Inspect([]ReturnLine{{SKUID: "a"}}, "やはり受け入れない", time.Now()); !errors.Is(err, ErrInspected) {
		t.Fatal(err)
	}
}
