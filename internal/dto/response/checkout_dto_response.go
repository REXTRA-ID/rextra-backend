package dto_response

type CheckoutPrepareResponse struct {
	Plan                 CheckoutPlanInfo          `json:"plan"`
	CurrentMembership    *CheckoutMembershipInfo   `json:"current_membership,omitempty"`
	EligibleVoucherCount int                       `json:"eligible_voucher_count"`
	EligibleDiscounts    []CheckoutDiscountInfo    `json:"eligible_discounts"`
	TokenBundles         []CheckoutTokenBundleInfo `json:"token_bundles"`
}

type CheckoutDiscountInfo struct {
	ID           string `json:"id"`
	Code         string `json:"code"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	DiscountType string `json:"discount_type"`
	Value        float64 `json:"value"`
}

type CheckoutPlanInfo struct {
	ID           string                     `json:"id"`
	PlanName     string                     `json:"plan_name"`
	TierLabel    string                     `json:"tier_label"`
	EmblemKey    string                     `json:"emblem_key"`
	DurationMode string                     `json:"duration_mode"`
	Durations    []CheckoutDurationInfo     `json:"durations"`
}

type CheckoutDurationInfo struct {
	ID             string  `json:"id"`
	DurationMonths int     `json:"duration_months"`
	Price          int64   `json:"price"`
	FinalPrice     int64   `json:"final_price"`
	DiscountPct    float64 `json:"discount_pct"`
	PricePerMonth  int64   `json:"price_per_month"`
}

type CheckoutMembershipInfo struct {
	PlanName       string `json:"plan_name"`
	DurationMonths int    `json:"duration_months"`
	RemainingDays  int    `json:"remaining_days"`
	EstimatedCredit int64 `json:"estimated_credit"`
}

type CheckoutTokenBundleInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	TokenAmount int64  `json:"token_amount"`
	PriceRp     int64  `json:"price_rp"`
	Label       string `json:"label,omitempty"`
}

type CheckoutCalculateResponse struct {
	MembershipPrice int64 `json:"membership_price"`
	TokenPrice      int64 `json:"token_price"`
	SubtotalAmount  int64 `json:"subtotal_amount"`
	DiscountAmount  int64 `json:"discount_amount"`
	DurationCredit  int64 `json:"duration_credit"`
	TotalAmount     int64 `json:"total_amount"`
	PromoApplied   bool   `json:"promo_applied"`
	PromoCode      string `json:"promo_code,omitempty"`
	PromoErrMsg    string `json:"promo_err_msg,omitempty"`
	RemainingDays   int   `json:"remaining_days"`
	CreditAvailable int64 `json:"credit_available"`
}

type CheckoutInitiateResponse struct {
	TransactionID string `json:"transaction_id"`
	PaymentURL    string `json:"payment_url"`
	PayCode       string `json:"pay_code,omitempty"`
	QrString      string `json:"qr_string,omitempty"`
	ExpiresAt     string `json:"expires_at"`
	TotalAmount   int64  `json:"total_amount"`
}

type CheckoutRepeatResponse struct {
	PlanID               *string `json:"plan_id,omitempty"`
	DurationID           *string `json:"duration_id,omitempty"`
	ChangeType           string  `json:"change_type"`
	TokenBundlePackageID *string `json:"token_bundle_package_id,omitempty"`
	PromoCode            *string `json:"promo_code,omitempty"`
	PromoExpired         bool    `json:"promo_expired"`
	// TokenAmount: the tokens bought, also when it was a custom amount.
	TokenAmount int64 `json:"token_amount"`
	// PlanAvailable: the plan and its length are still sold.
	PlanAvailable bool `json:"plan_available"`
	// BundleAvailable is false when the token bundle is no longer sold; the
	// bundle is then left out.
	BundleAvailable bool `json:"bundle_available"`
	// PendingTransactionID: an invoice still waiting to be paid, which
	// blocks a new one.
	PendingTransactionID string `json:"pending_transaction_id,omitempty"`
}

type InvoiceLinkResponse struct {
	URL       string `json:"url"`
	ExpiresAt string `json:"expires_at"`
}

type InvoiceEmailResponse struct {
	Email string `json:"email"`
}

type MyTransactionListResponse struct {
	ID            string                      `json:"id"`
	TransactionID string                      `json:"transaction_id"`
	ChangeType    string                      `json:"change_type"`
	PrimaryStatus string                      `json:"primary_status"`
	PaymentStatus string                      `json:"payment_status"`
	TotalAmount   int64                       `json:"total_amount"`
	Items         []MyTransactionItemPreview  `json:"items"`
	CreatedAt     string                      `json:"created_at"`
	PaidAt        string                      `json:"paid_at,omitempty"`
	ExpiresAt     string                      `json:"expires_at,omitempty"`
	TokenAmount   int64                       `json:"token_amount"`
}

type MyTransactionItemPreview struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

type MyTransactionDetailResponse struct {
	ID            string `json:"id"`
	TransactionID string `json:"transaction_id"`
	ChangeType    string `json:"change_type"`
	FromPlan      string `json:"from_plan,omitempty"`
	ToPlan        string `json:"to_plan"`
	FromDuration  int    `json:"from_duration_months,omitempty"`
	ToDuration    int    `json:"to_duration_months"`
	PrimaryStatus string `json:"primary_status"`
	PaymentStatus string `json:"payment_status"`
	PaymentMethod string `json:"payment_method,omitempty"`
	PaymentURL    string `json:"payment_url,omitempty"`
	PayCode       string `json:"pay_code,omitempty"`
	QrString      string `json:"qr_string,omitempty"`
	SubtotalAmount  int64  `json:"subtotal_amount"`
	DiscountAmount  int64  `json:"discount_amount"`
	DurationCredit  int64  `json:"duration_credit"`
	AdminFee        int64  `json:"admin_fee"`
	TotalAmount     int64  `json:"total_amount"`
	PromoCode       string `json:"promo_code,omitempty"`
	Items []MyTransactionItemDetail `json:"items"`
	// TokenAmount: tokens bought (TOKEN_TOPUP) or added with the plan.
	TokenAmount int64 `json:"token_amount"`
	CancelReason string `json:"cancel_reason,omitempty"`
	CancelNote   string `json:"cancel_note,omitempty"`
	CreatedAt  string `json:"created_at"`
	PaidAt     string `json:"paid_at,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
	CanceledAt string `json:"canceled_at,omitempty"`
	IsCancellable bool `json:"is_cancellable"`
	IsRepeatable  bool `json:"is_repeatable"`
}

type MyTransactionItemDetail struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Price       int64  `json:"price"`
	Quantity    int    `json:"quantity"`
	Subtotal    int64  `json:"subtotal"`
	TokenAmount       int64  `json:"token_amount,omitempty"`
	BundlePackageID   string `json:"bundle_package_id,omitempty"`
}

type PaymentChannelResponse struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	IconURL  string `json:"icon_url"`
	AdminFee int64  `json:"admin_fee"`
	MinAmount int64 `json:"min_amount"`
	MaxAmount int64 `json:"max_amount"`
	// NeedsPhone: ask the user for the e-wallet's mobile number (OVO).
	NeedsPhone bool `json:"needs_phone"`
}

// TokenTopupOptionsResponse is what the Token REXTRA page offers.
type TokenTopupOptionsResponse struct {
	Bundles   []TokenTopupBundle `json:"bundles"`
	Tiers     []TokenPriceTier   `json:"tiers"`
	MinTokens int64              `json:"min_tokens"`
	MaxTokens int64              `json:"max_tokens"`
	AdminFee  int64              `json:"admin_fee"`
}

type TokenTopupBundle struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	TokenAmount int64   `json:"token_amount"`
	PriceRp     int64   `json:"price_rp"`
	Label       *string `json:"label,omitempty"`
}

// TokenPriceTier: buying FromTokens..ToTokens (0 = no upper limit) tokens in
// one transaction costs PricePerToken each.
type TokenPriceTier struct {
	FromTokens    int64 `json:"from_tokens"`
	ToTokens      int64 `json:"to_tokens"`
	PricePerToken int64 `json:"price_per_token"`
}

// PromoInfo is a public promo as the Promo REXTRA page shows it, with
// whether it fits the purchase and what it would cut.
type PromoInfo struct {
	Code              string   `json:"code"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	AppliesTo         string   `json:"applies_to"`
	DiscountType      string   `json:"discount_type"`
	Value             float64  `json:"value"`
	MaxDiscountAmount *int64   `json:"max_discount_amount,omitempty"`
	MinPurchaseAmount *int64   `json:"min_purchase_amount,omitempty"`
	EndsAt            *string  `json:"ends_at,omitempty"`
	Remaining         *int     `json:"remaining,omitempty"`
	PlanTargets       []string `json:"plan_targets,omitempty"`
	Eligible          bool     `json:"eligible"`
	Reason            string   `json:"reason,omitempty"`
	DiscountAmount    int64    `json:"discount_amount"`
}

type TokenTopupCalculateResponse struct {
	TokenAmount    int64  `json:"token_amount"`
	TokenPrice     int64  `json:"token_price"`
	DiscountAmount int64  `json:"discount_amount"`
	AdminFee       int64  `json:"admin_fee"`
	TotalAmount    int64  `json:"total_amount"`
	PromoApplied   bool   `json:"promo_applied"`
	PromoCode      string `json:"promo_code,omitempty"`
	PromoErrMsg    string `json:"promo_err_msg,omitempty"`
}
