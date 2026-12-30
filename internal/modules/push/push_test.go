package push

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"rextra-backend/db/migrations"
	"rextra-backend/internal/entity"

	firebase "firebase.google.com/go/v4"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"google.golang.org/api/option"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const project = "demo"

// 10:00 WIB: reminders for the day are due since 09:00.
var now = time.Date(2027, 3, 10, 3, 0, 0, 0, time.UTC)

type fakeSender struct {
	got     []message
	results map[string]result
	err     error
}

func (f *fakeSender) Send(_ context.Context, ms []message) ([]result, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]result, len(ms))
	for i, m := range ms {
		f.got = append(f.got, m)
		out[i] = f.results[m.Token]
	}
	return out, nil
}

var migrate sync.Once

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
	migrate.Do(func() {
		must(t, db.Exec(`CREATE EXTENSION IF NOT EXISTS "uuid-ossp"`).Error)
		must(t, db.AutoMigrate(&entity.User{}, &entity.MembershipPlans{}, &entity.PlanDuration{}, &entity.Memberships{}, &entity.PaymentTransactions{}, &entity.PortfolioActivity{},
			&entity.ExplorationCatalogItem{}, &entity.ExplorationActivity{}, &entity.ExplorationStage{}))
		// Twice: the migration runs at every development start.
		must(t, migrations.AddPushTables(db))
		must(t, migrations.AddPushTables(db))
	})
	must(t, db.Exec("DELETE FROM push_devices").Error)
	return db
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newUser(t *testing.T, db *gorm.DB) uuid.UUID {
	t.Helper()
	u := entity.User{ID: uuid.New(), Fullname: "Uji", Email: uuid.NewString() + "@example.com", Password: "x", PhoneNumber: "0812", Role: entity.RoleUser}
	must(t, db.Create(&u).Error)
	return u.ID
}

// phone registers a phone two days before now.
func phone(t *testing.T, db *gorm.DB, user uuid.UUID) string {
	t.Helper()
	token := "tok-" + uuid.NewString()
	must(t, devices{db, project}.save(context.Background(), user.String(), token, project, "android", now.Add(-48*time.Hour)))
	return token
}

func pay(t *testing.T, db *gorm.DB, user uuid.UUID, status entity.PaymentStatus, at time.Time, edit func(*entity.PaymentTransactions)) string {
	t.Helper()
	p := entity.PaymentTransactions{TransactionID: "QA-" + uuid.NewString(), UserID: user, ChangeType: entity.ChangeTypeTokenTopup, ToPlan: "Token",
		TokenTopupAmount: 50, TotalAmount: 48500, PaymentStatus: status}
	p.CreatedAt, p.UpdatedAt = at, at
	if edit != nil {
		edit(&p)
	}
	must(t, db.Omit(clause.Associations).Create(&p).Error)
	return p.TransactionID
}

func member(t *testing.T, db *gorm.DB, user uuid.UUID, plan entity.PlanName, until time.Time) {
	t.Helper()
	m := entity.NewMembership(user, plan)
	m.ExpiredAt = &until
	must(t, db.Omit(clause.Associations).Create(&m).Error)
}

func activity(t *testing.T, db *gorm.DB, user uuid.UUID, name, status string, edited time.Time, stages ...entity.ExplorationStage) string {
	t.Helper()
	a := entity.ExplorationActivity{ID: uuid.New(), UserID: user, Name: name, Type: "Magang/KP", Status: status, CreatedAt: edited, UpdatedAt: edited, Stages: stages}
	must(t, db.Create(&a).Error)
	return a.ID.String()
}

func stage(name, day, status string) entity.ExplorationStage {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		panic(err)
	}
	return entity.ExplorationStage{Name: name, Date: &d, Status: status}
}

func tick(t *testing.T, db *gorm.DB, f *fakeSender, at time.Time) []message {
	t.Helper()
	f.got = nil
	must(t, worker{db: db, sender: f, project: project}.tick(context.Background(), at))
	return f.got
}

func TestPaymentResultIsSentOnce(t *testing.T) {
	db, f := testDB(t), &fakeSender{}
	user := newUser(t, db)
	token := phone(t, db, user)
	id := pay(t, db, user, entity.PaymentStatusPaid, now.Add(-time.Minute), nil)
	got := tick(t, db, f, now)
	want := message{Token: token, Key: "payment:" + id + ":paid", Title: "Pembayaran berhasil", Body: "50 token sudah masuk ke saldomu.", Route: "/club/payment/" + id}
	if len(got) != 1 || got[0] != want {
		t.Fatalf("got %+v", got)
	}
	if got := tick(t, db, f, now.Add(time.Minute)); len(got) != 0 {
		t.Fatalf("sent again: %+v", got)
	}
}

func TestPaymentMessages(t *testing.T) {
	plan := func(p *entity.PaymentTransactions) {
		p.ChangeType, p.ToPlan, p.TokenTopupAmount = entity.ChangeTypeUpgrade, "Plus", 0
	}
	past, soon := now.Add(-10*time.Minute), now.Add(-time.Minute)
	for name, c := range map[string]struct {
		status entity.PaymentStatus
		at     time.Time
		edit   func(*entity.PaymentTransactions)
		title  string
		body   string
	}{
		"plan paid":         {entity.PaymentStatusPaid, now, plan, "Pembayaran berhasil", "Paket Plus kamu sudah aktif."},
		"failed":            {entity.PaymentStatusFailed, now, nil, "Pembayaran belum berhasil", "Tagihan Rp48.500 gagal diproses. Buat pesanan baru untuk mencoba lagi."},
		"expired":           {entity.PaymentStatusExpired, now, nil, "Tagihan kedaluwarsa", "Tagihan Rp48.500 sudah lewat batas waktu. Buat pesanan baru kalau masih ingin melanjutkan."},
		"no webhook yet":    {entity.PaymentStatusPending, past, func(p *entity.PaymentTransactions) { p.ExpiresAt = &past }, "Tagihan kedaluwarsa", "Tagihan Rp48.500 sudah lewat batas waktu. Buat pesanan baru kalau masih ingin melanjutkan."},
		"just past expiry":  {entity.PaymentStatusPending, past, func(p *entity.PaymentTransactions) { p.ExpiresAt = &soon }, "", ""},
		"waiting":           {entity.PaymentStatusPending, now, nil, "", ""},
		"cancelled":         {entity.PaymentStatusCanceled, now, nil, "", ""},
		"free":              {entity.PaymentStatusPaid, now, func(p *entity.PaymentTransactions) { p.TotalAmount = 0 }, "", ""},
		"long ago":          {entity.PaymentStatusPaid, now.Add(-7 * time.Hour), nil, "", ""},
		"before this phone": {entity.PaymentStatusPaid, now.Add(-49 * time.Hour), nil, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			db, f := testDB(t), &fakeSender{}
			user := newUser(t, db)
			phone(t, db, user)
			pay(t, db, user, c.status, c.at, c.edit)
			got := tick(t, db, f, now)
			if c.title == "" {
				if len(got) != 0 {
					t.Fatalf("got %+v", got)
				}
			} else if len(got) != 1 || got[0].Title != c.title || got[0].Body != c.body {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestReplacedBillStaysQuietAndLatePaymentIsTold(t *testing.T) {
	db, f := testDB(t), &fakeSender{}
	user := newUser(t, db)
	phone(t, db, user)
	old := pay(t, db, user, entity.PaymentStatusExpired, now.Add(-time.Hour), nil)
	pay(t, db, user, entity.PaymentStatusPending, now.Add(-time.Minute), nil)
	if got := tick(t, db, f, now); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	must(t, db.Exec("UPDATE payment_transactions SET payment_status = 'paid', updated_at = ? WHERE transaction_id = ?", now, old).Error)
	if got := tick(t, db, f, now); len(got) != 1 || got[0].Title != "Pembayaran berhasil" {
		t.Fatalf("got %+v", got)
	}
}

func TestPlanReminders(t *testing.T) {
	for name, c := range map[string]struct {
		plan  entity.PlanName
		until time.Time
		at    time.Time
		title string
	}{
		"7 days":       {"Plus", time.Date(2027, 3, 17, 1, 0, 0, 0, time.UTC), now, "Paket Plus berakhir 7 hari lagi"},
		"3 days":       {"Max", time.Date(2027, 3, 13, 16, 0, 0, 0, time.UTC), now, "Paket Max berakhir 3 hari lagi"},
		"tomorrow":     {"Basic", time.Date(2027, 3, 11, 1, 0, 0, 0, time.UTC), now, "Paket Basic berakhir besok"},
		"WIB next day": {"Plus", time.Date(2027, 3, 16, 18, 0, 0, 0, time.UTC), now, "Paket Plus berakhir 7 hari lagi"},
		"5 days":       {"Plus", time.Date(2027, 3, 15, 1, 0, 0, 0, time.UTC), now, ""},
		"free trial":   {"Starter", time.Date(2027, 3, 17, 1, 0, 0, 0, time.UTC), now, ""},
		"before 9 WIB": {"Plus", time.Date(2027, 3, 17, 1, 0, 0, 0, time.UTC), now.Add(-90 * time.Minute), ""},
		"after 20 WIB": {"Plus", time.Date(2027, 3, 17, 1, 0, 0, 0, time.UTC), now.Add(10 * time.Hour), ""},
	} {
		t.Run(name, func(t *testing.T) {
			db, f := testDB(t), &fakeSender{}
			user := newUser(t, db)
			phone(t, db, user)
			member(t, db, user, c.plan, c.until)
			got := tick(t, db, f, c.at)
			if c.title == "" {
				if len(got) != 0 {
					t.Fatalf("got %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Title != c.title || got[0].Route != "/club/status" || !strings.HasPrefix(got[0].Body, "Aktif sampai 1") {
				t.Fatalf("got %+v", got)
			}
			if again := tick(t, db, f, c.at.Add(time.Hour)); len(again) != 0 {
				t.Fatalf("sent again: %+v", again)
			}
		})
	}
}

func TestActivityReminders(t *testing.T) {
	db, f := testDB(t), &fakeSender{}
	user, yesterday := newUser(t, db), now.Add(-24*time.Hour)
	phone(t, db, user)
	id := activity(t, db, user, "Magang Data", "ongoing", yesterday, stage("Tes", "2027-03-09", "waiting"), stage("Wawancara", "2027-03-11", "waiting"), stage("Berkas", "2027-03-10", "passed"))
	activity(t, db, user, "Batal", "canceled", yesterday, stage("Tes", "2027-03-11", "waiting"))
	activity(t, db, user, "Baru diubah", "planned", now.Add(-time.Minute), stage("Tes", "2027-03-11", "waiting"))
	got := tick(t, db, f, now)
	if len(got) != 1 || got[0].Title != "Besok: Wawancara" || got[0].Body != "Magang Data" || got[0].Route != "/eksplorasi/"+id {
		t.Fatalf("got %+v", got)
	}
	// Next day both: one notification, today's first.
	next := now.Add(24 * time.Hour)
	activity(t, db, user, "Lomba", "planned", yesterday, stage("Pendaftaran", "2027-03-12", "waiting"))
	got = tick(t, db, f, next)
	if len(got) != 1 || got[0].Title != "3 tenggat kegiatan hari ini dan besok" || got[0].Route != "/kalender" ||
		!strings.Contains(got[0].Body, "Hari ini: Wawancara (Magang Data)") {
		t.Fatalf("got %+v", got)
	}
	if again := tick(t, db, f, next.Add(time.Hour)); len(again) != 0 {
		t.Fatalf("sent again: %+v", again)
	}
}

func TestFailuresAreRetriedAndDeadPhonesRemoved(t *testing.T) {
	db := testDB(t)
	user := newUser(t, db)
	dead, busy, ok := phone(t, db, user), phone(t, db, user), phone(t, db, user)
	refused := phone(t, db, user)
	pay(t, db, user, entity.PaymentStatusPaid, now, nil)
	f := &fakeSender{results: map[string]result{dead: resultGone, busy: resultRetry, refused: resultRefused}}
	w := worker{db: db, sender: f, project: project}
	if err := w.tick(context.Background(), now); err == nil {
		t.Fatal("a busy service must slow the worker down")
	}
	f.results = nil
	got := tick(t, db, f, now)
	if len(got) != 1 || got[0].Token != busy {
		t.Fatalf("got %+v, want only %s (ok %s)", got, busy, ok)
	}
	var n int64
	db.Model(&entity.PushDevice{}).Where("token = ?", dead).Count(&n)
	if n != 0 {
		t.Fatal("dead phone kept")
	}
	pay(t, db, user, entity.PaymentStatusPaid, now, nil)
	f.err = errors.New("no network")
	if err := w.tick(context.Background(), now); err == nil {
		t.Fatal("no error")
	}
	f.err = nil
	if got := tick(t, db, f, now); len(got) != 3 {
		t.Fatalf("got %d, want 3", len(got))
	}
}

func TestPhoneChangesOwner(t *testing.T) {
	db, f, ctx := testDB(t), &fakeSender{}, context.Background()
	a, b := newUser(t, db), newUser(t, db)
	token := phone(t, db, a)
	d := devices{db, project}
	must(t, d.save(ctx, b.String(), token, project, "android", now.Add(-time.Hour)))
	pay(t, db, a, entity.PaymentStatusPaid, now, nil)
	if got := tick(t, db, f, now); len(got) != 0 {
		t.Fatalf("sent to the previous owner: %+v", got)
	}
	must(t, d.remove(ctx, a.String(), token))
	pay(t, db, b, entity.PaymentStatusPaid, now, nil)
	if got := tick(t, db, f, now); len(got) != 1 {
		t.Fatal("another account removed this phone")
	}
	must(t, d.remove(ctx, b.String(), token))
	pay(t, db, b, entity.PaymentStatusPaid, now, nil)
	if got := tick(t, db, f, now); len(got) != 0 {
		t.Fatal("sent after turning off")
	}
	for range maxDevices + 3 {
		phone(t, db, b)
	}
	var n int64
	db.Model(&entity.PushDevice{}).Where("user_id = ?", b).Count(&n)
	if n != maxDevices {
		t.Fatalf("%d phones", n)
	}
}

func call(h gin.HandlerFunc, user, body string) (int, map[string]any) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest("PUT", "/", strings.NewReader(body))
	ctx.Set("user_id", user)
	h(ctx)
	var out struct{ Data map[string]any }
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out.Data
}

func TestRequests(t *testing.T) {
	db := testDB(t)
	user := newUser(t, db).String()
	on, off := controller{devices{db, project}}, controller{devices{db, ""}}
	if code, data := call(off.config, user, ""); code != 200 || data["enabled"] != false {
		t.Fatalf("off: %d %v", code, data)
	}
	if code, data := call(on.config, user, ""); code != 200 || data["enabled"] != true || data["project_id"] != project {
		t.Fatalf("on: %d %v", code, data)
	}
	good := `{"token":"abc","project_id":"demo","platform":"android"}`
	for name, c := range map[string]struct {
		c    controller
		body string
		code int
	}{
		"ok":            {on, good, 200},
		"off":           {off, good, 400},
		"other project": {on, `{"token":"abc","project_id":"lain","platform":"android"}`, 400},
		"no token":      {on, `{"token":"","project_id":"demo","platform":"android"}`, 400},
		"platform":      {on, `{"token":"abc","project_id":"demo","platform":"tv"}`, 400},
		"too long":      {on, `{"token":"` + strings.Repeat("a", 5000) + `","project_id":"demo","platform":"android"}`, 400},
	} {
		if code, _ := call(c.c.register, user, c.body); code != c.code {
			t.Errorf("%s: %d, want %d", name, code, c.code)
		}
	}
	if code, _ := call(on.unregister, user, `{"token":"abc"}`); code != 200 {
		t.Fatalf("unregister: %d", code)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The real FCM client against canned replies of the FCM HTTP v1 API.
func TestFCMSender(t *testing.T) {
	var body string
	reply := func(status int, code string) *http.Response {
		b := `{"name":"projects/demo/messages/1"}`
		if status != 200 {
			b = `{"error":{"status":"X","message":"x","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"` + code + `"}]}}`
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(b))}
	}
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		switch s := string(raw); {
		case strings.Contains(s, `"gone"`):
			return reply(404, "UNREGISTERED"), nil
		case strings.Contains(s, `"sender"`):
			return reply(403, "SENDER_ID_MISMATCH"), nil
		case strings.Contains(s, `"bad"`):
			return reply(400, "INVALID_ARGUMENT"), nil
		case strings.Contains(s, `"quota"`):
			return reply(429, "QUOTA_EXCEEDED"), nil
		default:
			body = s
			return reply(200, ""), nil
		}
	})}
	ctx := context.Background()
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: project}, option.WithHTTPClient(client))
	must(t, err)
	mc, err := app.Messaging(ctx)
	must(t, err)
	got, err := fcm{mc}.Send(ctx, []message{{Token: "ok", Key: "k", Title: "Judul", Body: "Isi", Route: "/token"}, {Token: "gone"}, {Token: "sender"}, {Token: "bad"}, {Token: "quota"}})
	must(t, err)
	want := []result{resultSent, resultGone, resultGone, resultRefused, resultRetry}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("results %v, want %v", got, want)
		}
	}
	for _, part := range []string{`"tag":"k"`, `"route":"/token"`, `"title":"Judul"`, `"priority":"high"`, `"channel_id":"kabar"`} {
		if !strings.Contains(body, part) {
			t.Errorf("%s missing in %s", part, body)
		}
	}
}
