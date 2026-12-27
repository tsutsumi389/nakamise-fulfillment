// Package domain は業務ルールだけを持つ。DBや通信のことは知らず、標準ライブラリだけを使う。
package domain

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// deliveredAfter を過ぎても配達の登録がなければ、配達が済んだものとする。
const deliveredAfter = 7 * 24 * time.Hour

var (
	ErrShipmentNotFound = errors.New("発送する注文が見つかりません。注文の直後は、少し待ってからやり直してください")
	ErrInvalidTracking  = errors.New("運送会社と、英数字30文字までの送り状の番号を入力してください")
	ErrStopped          = errors.New("この注文は取り消されたため、発送できません")
	ErrAlreadyShipped   = errors.New("すでに発送しています")
	ErrAlreadyPacking   = errors.New("発送の準備が始まっています")
	ErrNotInTransit     = errors.New("発送してから、配達が済むまでの間だけ使えます")
)

// Status は発送の状態。
type Status string

const (
	Waiting   Status = "waiting"
	Packing   Status = "packing"
	Shipped   Status = "shipped"
	Delivered Status = "delivered"
	Stopped   Status = "stopped"
)

// Carrier は運送会社。
type Carrier string

const (
	Yamato    Carrier = "yamato"
	Sagawa    Carrier = "sagawa"
	JapanPost Carrier = "japan_post"
	Other     Carrier = "other"
)

// trackingURL は、後ろに送り状の番号を付けると追跡の画面になるURL。
var trackingURL = map[Carrier]string{
	Yamato:    "https://member.kms.kuronekoyamato.co.jp/parcel/detail?pno=",
	Sagawa:    "https://k2k.sagawa-exp.co.jp/p/sagawa/web/okurijosearch.do?okurijoNo=",
	JapanPost: "https://trackings.post.japanpost.jp/services/srv/search/direct?reqCodeNo1=",
	Other:     "",
}

var trackingNumber = regexp.MustCompile(`^[0-9A-Za-z]{0,30}$`)

// Tracking は、荷物を追うための情報。
type Tracking struct {
	Carrier Carrier
	Number  string // 追跡のない方法で送ったときは空
}

// NewTracking は、番号の空白とハイフンを除いて確かめる。
func NewTracking(c Carrier, number string) (Tracking, error) {
	number = strings.NewReplacer(" ", "", "　", "", "-", "").Replace(number)
	if _, ok := trackingURL[c]; !ok || !trackingNumber.MatchString(number) {
		return Tracking{}, ErrInvalidTracking
	}
	return Tracking{Carrier: c, Number: number}, nil
}

// URL は追跡の画面を返す。案内できないときは空。
func (t Tracking) URL() string {
	if t.Number == "" || trackingURL[t.Carrier] == "" {
		return ""
	}
	return trackingURL[t.Carrier] + t.Number
}

// StoppedBy は、発送を止めた人。
type StoppedBy string

const (
	ByBuyer StoppedBy = "buyer"
	ByShop  StoppedBy = "shop"
	ByStaff StoppedBy = "staff"
)

// Shipment は、店舗別注文1つ分の発送。
type Shipment struct {
	SellerOrderID string
	OrderID       string
	ShopID        string
	ReservationID string
	Status        Status
	Tracking      Tracking
	ShippedAt     time.Time
	DeliveredAt   time.Time
}

// StartPacking は準備を始める。始めていれば changed は false。
func (s *Shipment) StartPacking() (changed bool, err error) {
	switch s.Status {
	case Waiting:
		s.Status = Packing
		return true, nil
	case Packing:
		return false, nil
	case Stopped:
		return false, ErrStopped
	}
	return false, ErrAlreadyShipped
}

// Ship は発送したことにする。同じ内容の送り直しなら changed は false。
func (s *Shipment) Ship(t Tracking, now time.Time) (changed bool, err error) {
	switch s.Status {
	case Waiting, Packing:
		s.Status, s.Tracking, s.ShippedAt = Shipped, t, now
		return true, nil
	case Stopped:
		return false, ErrStopped
	}
	if s.Tracking == t {
		return false, nil
	}
	return false, ErrAlreadyShipped
}

// CorrectTracking は、登録を間違えた送り状を直す。
func (s *Shipment) CorrectTracking(t Tracking) (changed bool, err error) {
	if s.Status != Shipped {
		return false, ErrNotInTransit
	}
	changed = s.Tracking != t
	s.Tracking = t
	return changed, nil
}

// Deliver は配達が済んだことにする。
func (s *Shipment) Deliver(now time.Time) (changed bool, err error) {
	switch s.Status {
	case Delivered:
		return false, nil
	case Shipped:
		s.Status, s.DeliveredAt = Delivered, now
		return true, nil
	}
	return false, ErrNotInTransit
}

// OverdueBefore は、これより前に発送したものを、配達が済んだとみなす時刻を返す。
func OverdueBefore(now time.Time) time.Time { return now.Add(-deliveredAfter) }

// Stop は、注文の取消のために発送を止める。店舗と運営は、準備を始めた後でも止められる。
func (s *Shipment) Stop(by StoppedBy) (changed bool, err error) {
	switch s.Status {
	case Stopped:
		return false, nil
	case Packing:
		if by == ByBuyer {
			return false, ErrAlreadyPacking
		}
	case Shipped, Delivered:
		return false, ErrAlreadyShipped
	}
	s.Status = Stopped
	return true, nil
}
