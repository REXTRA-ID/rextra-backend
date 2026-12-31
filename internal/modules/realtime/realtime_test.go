package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type fakeStore struct {
	docs   map[string]map[string]any
	err    error
	during func(path string)
}

func (f *fakeStore) Set(_ context.Context, path string, data map[string]any) error {
	if f.during != nil {
		f.during(path)
	}
	if f.err != nil {
		return f.err
	}
	f.docs[path] = data
	return nil
}

func (f *fakeStore) Delete(_ context.Context, path string) error {
	delete(f.docs, path)
	return f.err
}

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp"`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.User{}, &entity.TokenWallet{}, &entity.PaymentTransactions{}); err != nil {
		t.Fatal(err)
	}
	// Twice: the migration runs at every development start.
	for range 2 {
		if err := migrations.AddRealtimeOutbox(db); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("DELETE FROM realtime_outbox").Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func newWallet(t *testing.T, db *gorm.DB, balance int64) string {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Omit(clause.Associations).Create(&entity.TokenWallet{UserID: u.ID, Balance: balance}).Error; err != nil {
		t.Fatal(err)
	}
	return u.ID.String()
}

func newPayment(t *testing.T, db *gorm.DB, userID string) string {
	t.Helper()
	p := entity.PaymentTransactions{TransactionID: "QA-" + uuid.NewString(), UserID: uuid.MustParse(userID), ChangeType: entity.ChangeTypeTokenTopup, PaymentStatus: entity.PaymentStatusPending}
	if err := db.Omit(clause.Associations).Create(&p).Error; err != nil {
		t.Fatal(err)
	}
	return p.TransactionID
}

func exec(t *testing.T, db *gorm.DB, q string, args ...any) {
	t.Helper()
	if err := db.Exec(q, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func queued(t *testing.T, db *gorm.DB, userID string) (n int64) {
	t.Helper()
	if err := db.Raw("SELECT count(*) FROM realtime_outbox WHERE user_id = ?", userID).Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func drain(t *testing.T, w worker) {
	t.Helper()
	if _, err := w.drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestPlainSQLWritesAreMirrored(t *testing.T) {
	db := testDB(t)
	f := &fakeStore{docs: map[string]map[string]any{}}
	w := worker{db, f}
	user := newWallet(t, db, 10)
	pay := newPayment(t, db, user)
	// REXTRA-AI charges tokens with its own SQL.
	exec(t, db, "UPDATE token_wallet SET balance = 7 WHERE user_id = ?", user)
	exec(t, db, "UPDATE payment_transactions SET payment_status = 'paid' WHERE transaction_id = ?", pay)
	drain(t, w)
	if got := f.docs["users/"+user+"/live/wallet"]["balance"]; got != int64(7) {
		t.Fatalf("balance = %v", got)
	}
	doc := f.docs["users/"+user+"/payments/"+pay]
	if doc["status"] != "paid" || len(doc) != 2 {
		t.Fatalf("payment doc = %v", doc)
	}
	if n := queued(t, db, user); n != 0 {
		t.Fatalf("%d rows left", n)
	}
	exec(t, db, "UPDATE token_wallet SET updated_at = now() WHERE user_id = ?", user)
	if n := queued(t, db, user); n != 0 {
		t.Fatal("an unchanged balance was queued")
	}
}

func TestRolledBackChangeIsNotMirrored(t *testing.T) {
	db := testDB(t)
	f := &fakeStore{docs: map[string]map[string]any{}}
	user := newWallet(t, db, 10)
	drain(t, worker{db, f})
	_ = db.Transaction(func(tx *gorm.DB) error {
		tx.Exec("UPDATE token_wallet SET balance = 0 WHERE user_id = ?", user)
		return errors.New("batal")
	})
	if n := queued(t, db, user); n != 0 {
		t.Fatalf("%d rows queued", n)
	}
}

func TestFirestoreDownKeepsTheChange(t *testing.T) {
	db := testDB(t)
	f := &fakeStore{docs: map[string]map[string]any{}, err: status.Error(codes.Unavailable, "down")}
	w := worker{db, f}
	user := newWallet(t, db, 1)
	exec(t, db, "UPDATE token_wallet SET balance = 2 WHERE user_id = ?", user)
	if _, err := w.drain(context.Background()); err == nil {
		t.Fatal("no error")
	}
	exec(t, db, "UPDATE token_wallet SET balance = 3 WHERE user_id = ?", user)
	if n := queued(t, db, user); n != 1 {
		t.Fatalf("%d rows queued, want 1", n)
	}
	f.err = nil
	drain(t, w)
	if got := f.docs["users/"+user+"/live/wallet"]["balance"]; got != int64(3) {
		t.Fatalf("balance = %v", got)
	}
}

func TestRefusedDocumentDoesNotBlockTheQueue(t *testing.T) {
	db := testDB(t)
	user := newWallet(t, db, 1)
	drain(t, worker{db, &fakeStore{docs: map[string]map[string]any{}, err: status.Error(codes.InvalidArgument, "bad path")}})
	if n := queued(t, db, user); n != 0 {
		t.Fatalf("%d rows left", n)
	}
}

func TestChangeDuringTheWriteIsSentAgain(t *testing.T) {
	db := testDB(t)
	f := &fakeStore{docs: map[string]map[string]any{}}
	w := worker{db, f}
	user := newWallet(t, db, 1)
	f.during = func(string) {
		f.during = nil
		exec(t, db, "UPDATE token_wallet SET balance = 2 WHERE user_id = ?", user)
	}
	drain(t, w)
	if n := queued(t, db, user); n != 1 {
		t.Fatal("the newer change was lost")
	}
	drain(t, w)
	if got := f.docs["users/"+user+"/live/wallet"]["balance"]; got != int64(2) {
		t.Fatalf("balance = %v", got)
	}
}

func TestDeletedRowsRemoveTheirDocuments(t *testing.T) {
	db := testDB(t)
	f := &fakeStore{docs: map[string]map[string]any{}}
	w := worker{db, f}
	user := newWallet(t, db, 1)
	pay := newPayment(t, db, user)
	drain(t, w)
	exec(t, db, "DELETE FROM payment_transactions WHERE transaction_id = ?", pay)
	exec(t, db, "DELETE FROM token_wallet WHERE user_id = ?", user)
	drain(t, w)
	for path := range f.docs {
		if strings.Contains(path, user) {
			t.Fatalf("%s is still there", path)
		}
	}
}

func TestPurchaseOfADeletedAccountLosesItsDocument(t *testing.T) {
	db := testDB(t)
	f := &fakeStore{docs: map[string]map[string]any{}}
	w := worker{db, f}
	user := newWallet(t, db, 1)
	pay := newPayment(t, db, user)
	drain(t, w)
	path := "users/" + user + "/payments/" + pay
	if f.docs[path] == nil {
		t.Fatal("no document to begin with")
	}
	exec(t, db, "DELETE FROM token_wallet WHERE user_id = ?", user)
	exec(t, db, "DELETE FROM users WHERE id = ?", user)
	exec(t, db, "INSERT INTO realtime_outbox (topic, entity_id, user_id) VALUES ('payment', ?, ?)", pay, user)
	drain(t, w)
	if f.docs[path] != nil {
		t.Fatal("the purchase row stays, its document must not")
	}
}

func TestOnlyOneServerMirrors(t *testing.T) {
	db := testDB(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	f := &fakeStore{docs: map[string]map[string]any{}}
	entered, release := make(chan struct{}), make(chan struct{})
	f.during = func(string) { f.during = nil; close(entered); <-release }
	newWallet(t, db, 1)
	done := make(chan error, 1)
	go func() { done <- worker{db, f}.lead(ctx) }()
	<-entered
	start := time.Now()
	if err := (worker{db, &fakeStore{}}).lead(ctx); err != nil || time.Since(start) > 2*time.Second {
		t.Fatalf("second worker: %v after %s", err, time.Since(start))
	}
	close(release)
	stop()
	<-done
}

type fakeIssuer struct{ err error }

func (f fakeIssuer) CustomToken(_ context.Context, uid string) (string, error) {
	return "token-" + uid, f.err
}

func openSession(c controller) (int, map[string]any) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest("POST", "/", nil)
	ctx.Set("user_id", "u1")
	c.open(ctx)
	var body struct{ Data map[string]any }
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body.Data
}

func TestSession(t *testing.T) {
	if code, data := openSession(controller{}); code != 200 || data["enabled"] != false || data["token"] != nil {
		t.Fatalf("off: %d %v", code, data)
	}
	if code, data := openSession(controller{"demo", fakeIssuer{}}); code != 200 || data["token"] != "token-u1" || data["user_id"] != "u1" || data["project_id"] != "demo" {
		t.Fatalf("on: %d %v", code, data)
	}
	if code, data := openSession(controller{"demo", fakeIssuer{errors.New("x")}}); code != 500 || data["token"] != nil {
		t.Fatalf("failed: %d %v", code, data)
	}
}

func TestConnectRefusesAnotherProject(t *testing.T) {
	t.Setenv("FIRESTORE_PROJECT_ID", "")
	if _, _, _, err := connect(context.Background()); !errors.Is(err, errDisabled) {
		t.Fatalf("err = %v", err)
	}
	t.Setenv("FIRESTORE_PROJECT_ID", "rextra-a")
	// {"project_id":"rextra-b"}
	t.Setenv("FIREBASE_SERVICE_ACCOUNT_KEY", "eyJwcm9qZWN0X2lkIjoicmV4dHJhLWIifQ==")
	if _, _, _, err := connect(context.Background()); err == nil || !strings.Contains(err.Error(), "rextra-b") {
		t.Fatalf("err = %v", err)
	}
	// Its own key wins over the Google login key. {"project_id":"rextra-c"}
	t.Setenv("FIRESTORE_SERVICE_ACCOUNT_KEY", "eyJwcm9qZWN0X2lkIjoicmV4dHJhLWMifQ==")
	if _, _, _, err := connect(context.Background()); err == nil || !strings.Contains(err.Error(), "rextra-c") {
		t.Fatalf("own key: %v", err)
	}
}

// Against the emulator: FIRESTORE_EMULATOR_HOST and FIREBASE_AUTH_EMULATOR_HOST.
func TestEmulatorRoundTrip(t *testing.T) {
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST not set")
	}
	t.Setenv("FIRESTORE_PROJECT_ID", "demo-rextra")
	t.Setenv("FIREBASE_SERVICE_ACCOUNT_KEY", "")
	ctx := context.Background()
	_, st, tokens, err := connect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	db := testDB(t)
	w := worker{db, st}
	user := newWallet(t, db, 5)
	drain(t, w)
	ref := st.(firestoreStore).client.Doc("users/" + user + "/live/wallet")
	snap, err := ref.Get(ctx)
	if err != nil || snap.Data()["balance"] != int64(5) || snap.Data()["updated_at"] == nil {
		t.Fatalf("doc = %v, %v", snap.Data(), err)
	}
	if token, err := tokens.CustomToken(ctx, user); err != nil || token == "" {
		t.Fatalf("token: %v", err)
	}
	exec(t, db, "DELETE FROM token_wallet WHERE user_id = ?", user)
	drain(t, w)
	if _, err := ref.Get(ctx); status.Code(err) != codes.NotFound {
		t.Fatalf("after delete: %v", err)
	}
}
