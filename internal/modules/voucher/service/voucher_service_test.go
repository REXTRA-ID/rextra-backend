package service

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"testing"

	"rextra-backend/internal/entity"
	"rextra-backend/internal/modules/voucher/repository"
	myerror "rextra-backend/internal/pkg/error"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// testDB opens TEST_DATABASE_URL (a throwaway database) and migrates the
// tables vouchers touch. Every test makes its own users and codes, so tests
// do not share rows.
func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	// Same driver settings as db/database.go: the simple protocol sends
	// driver values as text, which is where a []byte JSON value breaks.
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp"`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.User{}, &entity.TokenWallet{}, &entity.TokenLedger{}, &entity.Voucher{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func newUser(t *testing.T, db *gorm.DB, role entity.Role) uuid.UUID {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: role}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func newService(db *gorm.DB) VoucherService {
	return NewVoucherService(repository.NewVoucherRepository(db), db)
}

func oneCode(t *testing.T, db *gorm.DB, svc VoucherService) string {
	t.Helper()
	admin := newUser(t, db, entity.RoleAdmin)
	codes, err := svc.Generate(context.Background(), admin.String(), 1, 3, "")
	if err != nil {
		t.Fatal(err)
	}
	return codes[0]
}

func statusOf(err error) int {
	var my myerror.Error
	if errors.As(err, &my) {
		return my.StatusCode
	}
	return 0
}

func TestGenerateValidatesInput(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	admin := newUser(t, db, entity.RoleAdmin).String()
	for _, tc := range []struct {
		count  int
		amount int64
	}{{0, 3}, {501, 3}, {1, -1}, {1, 1001}} {
		if _, err := svc.Generate(context.Background(), admin, tc.count, tc.amount, ""); statusOf(err) != http.StatusBadRequest {
			t.Errorf("count=%d amount=%d: want 400, got %v", tc.count, tc.amount, err)
		}
	}
	codes, err := svc.Generate(context.Background(), admin, 2, 0, "SEKOLAH")
	if err != nil || len(codes) != 2 {
		t.Fatalf("codes=%v err=%v", codes, err)
	}
	var v entity.Voucher
	db.Where("code = ?", codes[0]).First(&v)
	if v.TokenAmount != 3 {
		t.Fatalf("default token amount: got %d", v.TokenAmount)
	}
}

func TestRedeemCreditsWalletAndLedger(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	code := oneCode(t, db, svc)
	user := newUser(t, db, entity.RoleUser)

	added, balance, err := svc.Redeem(context.Background(), user.String(), " "+code[:7]+code[7:]+" ")
	if err != nil {
		t.Fatal(err)
	}
	if added != 3 || balance != 3 {
		t.Fatalf("added=%d balance=%d", added, balance)
	}

	var v entity.Voucher
	db.Where("code = ?", code).First(&v)
	var rows []entity.TokenLedger
	db.Joins("JOIN token_wallet w ON w.id = token_ledger.wallet_id").Where("w.user_id = ?", user).Find(&rows)
	if len(rows) != 1 {
		t.Fatalf("ledger rows: %d", len(rows))
	}
	r := rows[0]
	if r.Direction != entity.DirectionIN || r.SourceType != entity.SourceTypeTopup || r.Amount != 3 || r.BalanceAfter != 3 {
		t.Fatalf("ledger row: %+v", r)
	}
	if r.ReferenceID == nil || *r.ReferenceID != v.ID {
		t.Fatalf("reference_id %v, voucher %v", r.ReferenceID, v.ID)
	}
	if r.Metadata["voucher_code"] != code {
		t.Fatalf("metadata %v", r.Metadata)
	}
	if v.RedeemedBy == nil || *v.RedeemedBy != user || v.RedeemedAt == nil {
		t.Fatalf("voucher not marked: %+v", v)
	}
}

func TestRedeemAddsToExistingWallet(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	code := oneCode(t, db, svc)
	user := newUser(t, db, entity.RoleUser)
	db.Create(&entity.TokenWallet{UserID: user, Balance: 4})

	_, balance, err := svc.Redeem(context.Background(), user.String(), code)
	if err != nil || balance != 7 {
		t.Fatalf("balance=%d err=%v", balance, err)
	}
}

func TestRedeemTwiceIs409(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	code := oneCode(t, db, svc)
	user := newUser(t, db, entity.RoleUser)

	if _, _, err := svc.Redeem(context.Background(), user.String(), code); err != nil {
		t.Fatal(err)
	}
	_, _, err := svc.Redeem(context.Background(), user.String(), code)
	if statusOf(err) != http.StatusConflict || err.Error() != "Kode akses sudah dipakai" {
		t.Fatalf("got %v (status %d)", err, statusOf(err))
	}
}

func TestRedeemUnknownIs404(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	user := newUser(t, db, entity.RoleUser)

	_, _, err := svc.Redeem(context.Background(), user.String(), "REXTRA-2222-3333-4444")
	if statusOf(err) != http.StatusNotFound {
		t.Fatalf("got %v", err)
	}
}

func TestRedeemConcurrentSameCode(t *testing.T) {
	db := testDB(t)
	svc := newService(db)
	code := oneCode(t, db, svc)
	users := []uuid.UUID{newUser(t, db, entity.RoleUser), newUser(t, db, entity.RoleUser)}

	var wg sync.WaitGroup
	errs := make([]error, len(users))
	for i, u := range users {
		wg.Add(1)
		go func(i int, u uuid.UUID) {
			defer wg.Done()
			_, _, errs[i] = svc.Redeem(context.Background(), u.String(), code)
		}(i, u)
	}
	wg.Wait()

	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if statusOf(err) != http.StatusConflict {
			t.Fatalf("unexpected error %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("successes: %d", ok)
	}
	var total int64
	db.Model(&entity.TokenWallet{}).Where("user_id IN ?", users).Select("COALESCE(SUM(balance),0)").Scan(&total)
	if total != 3 {
		t.Fatalf("total tokens: %d", total)
	}
}
