package dto_request

type CheckoutPrepareRequest struct {
	PlanID     string `form:"plan_id" binding:"required"`
	ChangeType string `form:"change_type" binding:"required,oneof=PEMBELIAN_BARU RENEWAL UPGRADE DOWNGRADE"`
}

type CheckoutCalculateRequest struct {
	PlanID               string  `json:"plan_id" binding:"required"`
	DurationID           string  `json:"duration_id" binding:"required"`
	ChangeType           string  `json:"change_type" binding:"omitempty,oneof=PEMBELIAN_BARU RENEWAL UPGRADE DOWNGRADE"`
	TokenBundlePackageID *string `json:"token_bundle_package_id"`
	PromoCode            *string `json:"promo_code"`
	UseCredit            bool    `json:"use_credit"`
}

type CheckoutInitiateRequest struct {
	PlanID               string  `json:"plan_id" binding:"required"`
	DurationID           string  `json:"duration_id" binding:"required"`
	ChangeType           string  `json:"change_type" binding:"omitempty,oneof=PEMBELIAN_BARU RENEWAL UPGRADE DOWNGRADE"`
	TokenBundlePackageID *string `json:"token_bundle_package_id"`
	PromoCode            *string `json:"promo_code"`
	UseCredit            bool    `json:"use_credit"`
	PaymentMethod        string  `json:"payment_method" binding:"required"`
	// PhoneNumber is the OVO number that approves the bill (OVO only).
	PhoneNumber *string `json:"phone_number"`
}

// TokenTopupRequest buys a bundle (BundleID) or a custom amount
// (TokenAmount), never both.
type TokenTopupRequest struct {
	BundleID      *string `json:"bundle_id"`
	TokenAmount   int64   `json:"token_amount"`
	PaymentMethod string  `json:"payment_method" binding:"required"`
	PhoneNumber   *string `json:"phone_number"`
	PromoCode     *string `json:"promo_code"`
}

// TokenTopupCalculateRequest prices a token purchase before paying.
type TokenTopupCalculateRequest struct {
	BundleID    *string `json:"bundle_id"`
	TokenAmount int64   `json:"token_amount"`
	PromoCode   *string `json:"promo_code"`
}

// PromoListRequest names the purchase the promo list is for: a plan
// duration, tokens (a bundle or an amount), or both.
type PromoListRequest struct {
	PlanID      string `form:"plan_id"`
	DurationID  string `form:"duration_id"`
	BundleID    string `form:"bundle_id"`
	TokenAmount int64  `form:"token_amount"`
}

type CheckoutCancelRequest struct {
	CancelReason string  `json:"cancel_reason" binding:"required,oneof=CHANGE_ORDER BUDGET NOT_NOW PAYMENT_ISSUE OTHER"`
	CancelNote   *string `json:"cancel_note"`
}
