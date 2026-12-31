package dto_request

import "time"

type MakeNewTransactionMembershipRequest struct {
	PlanID        string  `json:"plan_id" binding:"required"`
	DurationID    string  `json:"duration_id" binding:"required"`
	ChangeType    string  `json:"change_type" binding:"required,oneof=PEMBELIAN_BARU RENEWAL UPGRADE DOWNGRADE"`
	PaymentMethod string  `json:"payment_method" binding:"required"`
	PromoCode     *string `json:"promo_code"`
}

type CalculatePriceRequest struct {
	PlanID     string  `json:"plan_id" binding:"required"`
	DurationID string  `json:"duration_id" binding:"required"`
	ChangeType string  `json:"change_type" binding:"required,oneof=PEMBELIAN_BARU RENEWAL UPGRADE DOWNGRADE"`
	PromoCode  *string `json:"promo_code"`
}

type PaymentTransactionFilterRequest struct {
	Page     int    `form:"page" binding:"omitempty,min=0"`
	PageSize int    `form:"page_size" binding:"omitempty,min=1,max=100"`
	Status   string `form:"status" binding:"omitempty,oneof=pending paid failed expired cancelled"`
	PlanName string `form:"plan_name" binding:"omitempty"`
	UserID   string `form:"user_id" binding:"omitempty"`
	DateFrom string `form:"date_from" binding:"omitempty"`
	DateTo   string `form:"date_to" binding:"omitempty"`
	Search   string `form:"search" binding:"omitempty"`
}

type MyTransactionFilterRequest struct {
	Page     int    `form:"page" binding:"omitempty,min=0"`
	PageSize int    `form:"page_size" binding:"omitempty,min=1,max=100"`
	Status   string `form:"status" binding:"omitempty,oneof=pending paid failed expired cancelled"`
	// Category: club (plans, with or without tokens) or token (anything
	// that adds tokens).
	Category string `form:"category" binding:"omitempty,oneof=club token"`
	// Search: part of the transaction ID or of an item's name.
	Search string `form:"search" binding:"omitempty,max=100"`
	// State is the status the app shows: success, pending (still payable),
	// failed (failed, expired, or pending past its deadline), cancelled.
	State string `form:"state" binding:"omitempty,oneof=success pending failed cancelled"`
	// From (included) and To (excluded) go together and span at most 31
	// days. They are moments, so a day starts and ends in the phone's zone.
	From time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00"`
	To   time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00"`
}

type CancelTransactionRequest struct {
	Note string `json:"note" binding:"required,min=5"`
}

