package account

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"
	"rextra-backend/internal/middleware"
	myjwt "rextra-backend/internal/pkg/jwt"

	"firebase.google.com/go/v4/auth"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var (
	migrate    sync.Once
	migrateErr error
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(t, err)
	migrate.Do(func() { migrateErr = migrations.Migrate(db) })
	must(t, migrateErr)
	return db
}

func newUser(t *testing.T, db *gorm.DB, role entity.Role) entity.User {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Sari Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "081234", Role: role}
	must(t, db.Create(&u).Error)
	return u
}

func exec(t *testing.T, db *gorm.DB, q string, args ...any) {
	t.Helper()
	must(t, db.Exec(q, args...).Error)
}

// mentions lists every table that still holds text in any row.
func mentions(t *testing.T, db *gorm.DB, text string) []string {
	t.Helper()
	var tables, found []string
	must(t, db.Raw("SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' ORDER BY 1").Scan(&tables).Error)
	for _, table := range tables {
		var n int64
		must(t, db.Raw(`SELECT count(*) FROM "`+table+`" x WHERE x::text LIKE ?`, "%"+text+"%").Scan(&n).Error)
		if n > 0 {
			found = append(found, table)
		}
	}
	return found
}

// fill gives the user rows in tables whose foreign keys block a plain delete,
// and in tables without a foreign key at all.
func fill(t *testing.T, db *gorm.DB, u entity.User) (transactionID string) {
	t.Helper()
	id, trx := u.ID.String(), "TRX-"+uuid.NewString()
	member, wallet, ledger := uuid.New(), uuid.New(), uuid.New()
	exec(t, db, "INSERT INTO sessions (user_id, token, expires_at, auth_provider) VALUES (?, ?, now(), 'local')", id, uuid.NewString())
	m := entity.NewMembership(u.ID, entity.PlanNameStandard)
	m.ID = member
	must(t, db.Omit("Plan", "PlanDuration", "User").Create(&m).Error)
	must(t, db.Create(&entity.TokenWallet{ID: wallet, UserID: u.ID, Balance: 5}).Error)
	must(t, db.Create(&entity.TokenLedger{ID: ledger, WalletID: wallet, Direction: entity.DirectionIN, Amount: 5, BalanceAfter: 5, SourceType: entity.SourceTypeMembership, Description: "x"}).Error)
	poin := entity.NewPoinTransaction(u.ID, member, entity.PoinTypeEarn, entity.PoinSourceMembershipPurchase, 0, 5, nil, "x")
	must(t, db.Create(&poin).Error)
	exec(t, db, `INSERT INTO payment_transactions (id, transaction_id, user_id, membership_id, change_type, to_plan, to_duration_months, payment_status, user_name, user_email, total_amount, pay_code, payment_callback_data)
		VALUES (?, ?, ?, ?, 'new', 'Plus', 1, 'paid', ?, ?, 53500, '8808123', '{"payer":"Sari Uji"}')`, uuid.New(), trx, id, member, u.Fullname, u.Email)
	exec(t, db, "INSERT INTO personas (user_id, persona_type) VALUES (?, 'pathfinder')", id)
	exec(t, db, "INSERT INTO vouchers (code, token_amount, created_by, redeemed_by, redeemed_at) VALUES (?, 5, ?, ?, now())", uuid.NewString(), uuid.New(), id)
	exec(t, db, "INSERT INTO redemption_codes (code, token_value, is_used, redeemed_by) VALUES (?, 5, true, ?)", uuid.NewString(), id)

	// A test session with both kinds of feedback, and the text REXTRA-AI keeps.
	var session, feedback, obstacle, expertObstacle int64
	scan := func(into *int64, q string, args ...any) { t.Helper(); must(t, db.Raw(q, args...).Scan(into).Error) }
	token := uuid.NewString()
	scan(&session, "INSERT INTO careerprofile_test_sessions (user_id, session_token, status, started_at) VALUES (?, ?, 'completed', now()) RETURNING id", id, token)
	exec(t, db, "CREATE TABLE IF NOT EXISTS ai_cache (key varchar(255) PRIMARY KEY, value text NOT NULL, expires_at timestamptz NOT NULL)")
	exec(t, db, "INSERT INTO ai_cache VALUES (?, ?, now())", "ikigai:content:"+token, id)
	scan(&obstacle, "INSERT INTO careerprofile_obstacle_options (key, label) VALUES (?, 'x') RETURNING id", token[:30])
	scan(&expertObstacle, "INSERT INTO careerprofile_expert_obstacle_options (key, label) VALUES (?, 'x') RETURNING id", token[:30])
	scan(&feedback, "INSERT INTO kenalidiri_feedback (test_category, test_session_id, respondent_type, respondent_user_id) VALUES ('CAREER_PROFILE', ?, 'STUDENT', ?) RETURNING id", session, id)
	exec(t, db, "INSERT INTO careerprofile_feedback_student (feedback_id, ease_score, relevance_score, satisfaction_score) VALUES (?, 5, 5, 5)", feedback)
	exec(t, db, "INSERT INTO careerprofile_feedback_obstacles (feedback_id, obstacle_id) VALUES (?, ?)", feedback, obstacle)
	exec(t, db, "INSERT INTO careerprofile_feedback_expert (feedback_id, accuracy_score, logic_score, usefulness_score, expert_name) VALUES (?, 5, 5, 5, 'x')", feedback)
	exec(t, db, "INSERT INTO careerprofile_feedback_expert_obstacles (feedback_id, obstacle_id) VALUES (?, ?)", feedback, expertObstacle)
	exec(t, db, "INSERT INTO ai_reports (id, user_id, feature, reason, content, status, created_at) VALUES (?, ?, 'ikigai', 'harmful', ?, 'open', now())", uuid.New(), id, u.Email)
	return trx
}

func TestDeleteLeavesOnlyAnAnonymousPurchase(t *testing.T) {
	db := testDB(t)
	u, other := newUser(t, db, entity.RoleUser), newUser(t, db, entity.RoleUser)
	trx, otherTrx := fill(t, db, u), fill(t, db, other)
	before := mentions(t, db, other.ID.String())

	must(t, Service{db: db}.Delete(context.Background(), u.ID.String()))

	if got := mentions(t, db, u.Email); len(got) > 0 {
		t.Errorf("email still in %v", got)
	}
	// The outbox removes the Firestore copies once it is worked through.
	if got := mentions(t, db, u.ID.String()); !slices.Equal(got, []string{"payment_transactions", "realtime_outbox"}) {
		t.Errorf("user id still in %v", got)
	}
	var row entity.PaymentTransactions
	must(t, db.Where("transaction_id = ?", trx).Take(&row).Error)
	if row.TotalAmount != 53500 || row.UserName != "" || row.PayCode != nil || row.PaymentCallbackData != nil || row.MembershipID != nil {
		t.Errorf("purchase = %+v", row)
	}
	if got := mentions(t, db, other.ID.String()); !slices.Equal(got, before) {
		t.Errorf("another account lost rows: %v, was %v", got, before)
	}
	var kept entity.PaymentTransactions
	must(t, db.Where("transaction_id = ?", otherTrx).Take(&kept).Error)
	if kept.UserEmail != other.Email {
		t.Error("another account's purchase changed")
	}
	must(t, Service{db: db}.Delete(context.Background(), other.ID.String()))
}

// A new column that can hold a user must be deleted or anonymised: add it to
// statements (or let it cascade), then here.
func TestEveryUserColumnIsHandled(t *testing.T) {
	db := testDB(t)
	cascades := map[string]bool{}
	var names []string
	must(t, db.Raw(`SELECT c.conrelid::regclass::text || '.' || a.attname FROM pg_constraint c
		JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
		WHERE c.contype = 'f' AND c.confrelid = 'users'::regclass AND c.confdeltype IN ('c', 'n')`).Scan(&names).Error)
	for _, n := range names {
		cascades[n] = true
	}
	// Columns about admins, or that only look like a user.
	ignored := []string{
		"deleted_emails.hash", "custom_pricing_config.guardrail_ack_by", "custom_pricing_config.updated_by", "token_ledger.operator_id",
		"discounts.created_by", "discounts.updated_by", "discounts.max_redemptions_per_user", "membership_plans.active_users", "vouchers.created_by",
		"fit_check_results.user_riasec_code_id", "realtime_outbox.user_id",
		"users.email", "users.phone_number", "users.fullname",
	}
	names = nil
	must(t, db.Raw(`SELECT table_name || '.' || column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND column_name ~ '(user|email|phone|fullname|_by$|operator)' ORDER BY 1`).Scan(&names).Error)
	all := strings.Join(statements, "\n")
	for _, n := range names {
		table, column, _ := strings.Cut(n, ".")
		if cascades[n] || slices.Contains(ignored, n) {
			continue
		}
		if !strings.Contains(all, " "+table+" ") || !strings.Contains(all, column) {
			t.Errorf("%s is not handled when an account is deleted", n)
		}
	}
}

func TestDeleteRefuses(t *testing.T) {
	db := testDB(t)
	del := func(u entity.User) error { return Service{db: db}.Delete(context.Background(), u.ID.String()) }

	if err := del(newUser(t, db, entity.RoleAdmin)); err == nil {
		t.Error("an admin must be refused")
	}
	if err := del(entity.User{ID: uuid.New()}); err == nil {
		t.Error("an unknown account must be refused")
	}

	u := newUser(t, db, entity.RoleUser)
	bill := fill(t, db, u)
	exec(t, db, "UPDATE payment_transactions SET payment_status = 'pending', expires_at = ? WHERE transaction_id = ?", time.Now().Add(time.Hour), bill)
	if err := del(u); err == nil || !strings.Contains(err.Error(), "tagihan") {
		t.Errorf("an open bill must be refused, got %v", err)
	}
	exec(t, db, "UPDATE payment_transactions SET expires_at = ? WHERE transaction_id = ?", time.Now().Add(-time.Hour), bill)
	must(t, del(u))
}

type fakeFirebase struct {
	deleted []string
	err     error
}

func (f *fakeFirebase) GetUserByEmail(context.Context, string) (*auth.UserRecord, error) {
	return &auth.UserRecord{UserInfo: &auth.UserInfo{UID: "google-uid"}}, nil
}

func (f *fakeFirebase) DeleteUser(_ context.Context, uid string) error {
	f.deleted = append(f.deleted, uid)
	return f.err
}

func TestFirebaseSignInsGoToo(t *testing.T) {
	db := testDB(t)
	u := newUser(t, db, entity.RoleUser)
	broken := &fakeFirebase{err: errors.New("offline")}
	if err := (Service{db: db, firebase: broken}).Delete(context.Background(), u.ID.String()); err == nil {
		t.Fatal("a Firebase failure must be reported")
	}
	if len(mentions(t, db, u.Email)) == 0 {
		t.Fatal("the account must survive a failed delete")
	}
	f := &fakeFirebase{}
	must(t, Service{db: db, firebase: f}.Delete(context.Background(), u.ID.String()))
	if !slices.Equal(f.deleted, []string{u.ID.String(), "google-uid"}) {
		t.Fatalf("deleted %v", f.deleted)
	}
}

func TestWhatOutlivesAnAccountIsRemovedInTime(t *testing.T) {
	db, ctx := testDB(t), context.Background()
	gone, active := newUser(t, db, entity.RoleUser), newUser(t, db, entity.RoleUser)
	bill, kept := fill(t, db, gone), fill(t, db, active)
	promo := entity.Discounts{ID: uuid.New(), Code: uuid.NewString()[:20], Name: "Uji", DiscountType: "PERCENT", Value: 10, AppliesTo: "GLOBAL", Status: "ACTIVE", CreatedBy: uuid.NewString()}
	must(t, db.Create(&promo).Error)
	for _, b := range []string{bill, kept} {
		exec(t, db, `INSERT INTO discount_redemptions (discount_id, user_id, transaction_id, code_snapshot, applied_at)
			SELECT ?, user_id, transaction_id, 'UJI', now() FROM payment_transactions WHERE transaction_id = ?`, promo.ID, b)
	}
	// An active account's old purchase, even with a date set by mistake.
	exec(t, db, "UPDATE payment_transactions SET created_at = now() - interval '2 years', purge_after = now() - interval '1 year' WHERE transaction_id = ?", kept)
	recently := func(email string) bool {
		t.Helper()
		ok, err := RecentlyDeleted(ctx, db, email)
		must(t, err)
		return ok
	}
	rows := func(id string) (n int64) {
		t.Helper()
		must(t, db.Raw(`SELECT (SELECT count(*) FROM payment_transactions WHERE transaction_id = @id)
			+ (SELECT count(*) FROM discount_redemptions WHERE transaction_id = @id)`, map[string]any{"id": id}).Scan(&n).Error)
		return n
	}

	must(t, Service{db: db}.Delete(ctx, gone.ID.String()))
	must(t, Purge(ctx, db))
	if rows(bill) != 2 || !recently("  "+strings.ToUpper(gone.Email)) || recently(active.Email) {
		t.Fatal("the purchase and the mark must stay for now")
	}
	exec(t, db, "UPDATE payment_transactions SET purge_after = purge_after - interval '9 years 11 months' WHERE transaction_id = ?", bill)
	exec(t, db, "UPDATE deleted_emails SET deleted_at = deleted_at - interval '1 month' WHERE hash = ?", emailHash(gone.Email))
	if recently(gone.Email) {
		t.Error("the mark must stop counting after a month, also before a purge")
	}
	must(t, Purge(ctx, db))
	if rows(bill) != 2 {
		t.Error("the purchase must stay for ten years")
	}
	exec(t, db, "UPDATE payment_transactions SET purge_after = purge_after - interval '1 month' WHERE transaction_id = ?", bill)
	must(t, Purge(ctx, db))
	if rows(bill) != 0 || rows(kept) != 2 {
		t.Errorf("left: deleted account %d, active account %d; want 0 and 2", rows(bill), rows(kept))
	}
	var marks int64
	must(t, db.Raw("SELECT count(*) FROM deleted_emails WHERE hash = ?", emailHash(gone.Email)).Scan(&marks).Error)
	if marks != 0 {
		t.Error("the mark must be removed")
	}

	// Deleting the same email twice starts the month again.
	again := gone
	again.ID = uuid.New()
	exec(t, db, "INSERT INTO deleted_emails VALUES (?, now() - interval '40 days')", emailHash(gone.Email))
	must(t, db.Create(&again).Error)
	must(t, Service{db: db}.Delete(ctx, again.ID.String()))
	if !recently(gone.Email) {
		t.Error("the second deletion must count")
	}
	must(t, Service{db: db}.Delete(ctx, active.ID.String()))
	exec(t, db, "DELETE FROM discount_redemptions WHERE discount_id = ?", promo.ID)
	exec(t, db, "DELETE FROM discounts WHERE id = ?", promo.ID)
}

type fakeGateway func(id string) error

func (f fakeGateway) SyncWithGateway(_ context.Context, id string) error { return f(id) }

func TestAPaymentOnItsWayIsActivatedFirst(t *testing.T) {
	db, ctx := testDB(t), context.Background()
	u := newUser(t, db, entity.RoleUser)
	bill := fill(t, db, u)
	exec(t, db, "UPDATE payment_transactions SET payment_status = 'cancelled', payment_external_id = 'pr-uji', created_at = now() WHERE transaction_id = ?", bill)
	asked := 0
	s := Service{db: db, payments: fakeGateway(func(id string) error {
		asked++
		return db.Exec("UPDATE payment_transactions SET payment_status = 'paid' WHERE transaction_id = ?", id).Error
	})}
	if err := s.Delete(ctx, u.ID.String()); err == nil || !strings.Contains(err.Error(), "baru saja masuk") {
		t.Fatalf("the first try must stop, got %v", err)
	}
	must(t, s.Delete(ctx, u.ID.String()))
	if asked != 1 {
		t.Errorf("asked %d times, want 1", asked)
	}

	// Xendit out of reach does not hold up a deletion.
	u = newUser(t, db, entity.RoleUser)
	exec(t, db, "UPDATE payment_transactions SET payment_status = 'expired', payment_external_id = 'pr-uji', created_at = now() WHERE transaction_id = ?", fill(t, db, u))
	s.payments = fakeGateway(func(string) error { return errors.New("offline") })
	must(t, s.Delete(ctx, u.ID.String()))
}

func TestHTTP(t *testing.T) {
	t.Setenv("JWT_SECRET", "test-secret")
	gin.SetMode(gin.TestMode)
	db := testDB(t)
	app := gin.New()
	register(app, Service{db: db}, middleware.New(db))
	call := func(method, path string, as *entity.User, body string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if as != nil {
			tok, err := myjwt.GenerateToken(map[string]string{"user_id": as.ID.String(), myjwt.ClaimPurpose: myjwt.PurposeAccess}, time.Hour)
			must(t, err)
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec.Code
	}
	u, asked, admin := newUser(t, db, entity.RoleUser), newUser(t, db, entity.RoleUser), newUser(t, db, entity.RoleAdmin)
	const me, support = "/api/v1/auth/me", "/api/v1/admin/accounts"
	byEmail := `{"email":"` + asked.Email + `","confirm":"HAPUS"}`
	for _, step := range []struct {
		name, method, path string
		as                 *entity.User
		body               string
		want               int
	}{
		{"public page", "GET", "/hapus-akun", nil, "", 200},
		{"not logged in", "DELETE", me, nil, `{"confirm":"HAPUS"}`, 401},
		{"no confirmation", "DELETE", me, &u, ``, 400},
		{"wrong word", "DELETE", me, &u, `{"confirm":"ya"}`, 400},
		{"user on the support route", "DELETE", support, &u, byEmail, 403},
		{"confirmed", "DELETE", me, &u, `{"confirm":"HAPUS"}`, 200},
		{"old token afterwards", "DELETE", me, &u, `{"confirm":"HAPUS"}`, 401},
		{"support", "DELETE", support, &admin, byEmail, 200},
		{"support again", "DELETE", support, &admin, byEmail, 404},
	} {
		if got := call(step.method, step.path, step.as, step.body); got != step.want {
			t.Errorf("%s: %d, want %d", step.name, got, step.want)
		}
	}
	if len(mentions(t, db, u.Email))+len(mentions(t, db, asked.Email)) > 0 {
		t.Error("accounts still there")
	}
	exec(t, db, "DELETE FROM users WHERE id = ?", admin.ID)
}
