package domain

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrReturnNotFound    = errors.New("検品する返品が見つかりません。承認の直後は、少し待ってからやり直してください")
	ErrInvalidInspection = errors.New("返品のすべての商品について、受け入れる数と、販売できる数を正しく入力してください")
	ErrNoteRequired      = errors.New("受け入れない商品があるときは、お客さまへの説明を入力してください")
	ErrNoteTooLong       = errors.New("お客さまへの説明は200文字までです")
	ErrInspected         = errors.New("検品の結果は、すでに登録されています")
)

// ReturnLine は、返品される1つの商品。
type ReturnLine struct {
	SKUID    string
	Quantity int64
	Accepted int64 // 受け入れて、返金する数
	Restock  int64 // そのうち、もう一度販売できる数
}

// Return は、店舗が承認した返品。
type Return struct {
	ID            string
	SellerOrderID string
	OrderID       string
	ShopID        string
	Lines         []ReturnLine
	Note          string
	InspectedAt   time.Time
}

// Inspect は検品の結果を決める。同じ結果の送り直しなら changed は false。
func (r *Return) Inspect(results []ReturnLine, note string, now time.Time) (changed bool, err error) {
	note = strings.TrimSpace(note)
	bySKU := map[string]ReturnLine{}
	for _, l := range results {
		bySKU[l.SKUID] = l
	}
	if len(bySKU) != len(results) || len(results) != len(r.Lines) {
		return false, ErrInvalidInspection
	}
	lines, same, refused := make([]ReturnLine, len(r.Lines)), note == r.Note, false
	for i, l := range r.Lines {
		got, ok := bySKU[l.SKUID]
		if !ok || got.Accepted < 0 || got.Accepted > l.Quantity || got.Restock < 0 || got.Restock > got.Accepted {
			return false, ErrInvalidInspection
		}
		same = same && got.Accepted == l.Accepted && got.Restock == l.Restock
		refused = refused || got.Accepted < l.Quantity
		lines[i] = ReturnLine{SKUID: l.SKUID, Quantity: l.Quantity, Accepted: got.Accepted, Restock: got.Restock}
	}
	switch {
	case !r.InspectedAt.IsZero() && same:
		return false, nil
	case !r.InspectedAt.IsZero():
		return false, ErrInspected
	case refused && note == "":
		return false, ErrNoteRequired
	case utf8.RuneCountInString(note) > 200:
		return false, ErrNoteTooLong
	}
	r.Lines, r.Note, r.InspectedAt = lines, note, now
	return true, nil
}
