package push

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"rextra-backend/internal/entity"
)

const (
	paymentWindow = 6 * time.Hour
	// expiryGrace waits for a payment made in the last minute.
	expiryGrace = 5 * time.Minute

	// Reminders go out from 09.00 WIB; a server that was down catches up
	// until 20.00.
	remindFrom, remindUntil = 9, 20
	dayLayout               = "2006-01-02"
)

var (
	wib    = time.FixedZone("WIB", 7*3600)
	months = []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}
)

type message struct {
	Token string
	// Key says what this is about; a phone gets each key once.
	Key   string
	Title string
	Body  string
	Route string
}

func (w worker) due(ctx context.Context, now time.Time) ([]message, error) {
	out, err := w.payments(ctx, now)
	if err != nil {
		return nil, err
	}
	local := now.In(wib)
	if local.Hour() < remindFrom || local.Hour() >= remindUntil {
		return out, nil
	}
	start := time.Date(local.Year(), local.Month(), local.Day(), remindFrom, 0, 0, 0, wib)
	for _, f := range []func(context.Context, time.Time, time.Time) ([]message, error){w.plans, w.activities} {
		ms, err := f(ctx, now, start)
		if err != nil {
			return nil, err
		}
		out = append(out, ms...)
	}
	return out, nil
}

// payments tells how a bill ended. The user cancelled it themselves otherwise.
// An unpaid bill that was already replaced by a new one is not mentioned.
func (w worker) payments(ctx context.Context, now time.Time) ([]message, error) {
	var rows []struct {
		Token, TransactionID, State, ToPlan string
		ChangeType                          entity.ChangeType
		TokenTopupAmount, TotalAmount       int64
	}
	err := w.db.WithContext(ctx).Raw(`
		SELECT d.token, b.* FROM push_devices d
		JOIN (
			SELECT user_id, transaction_id, change_type, to_plan, token_topup_amount, total_amount, created_at,
				CASE WHEN payment_status = 'pending' THEN 'expired' ELSE payment_status END AS state,
				CASE WHEN payment_status = 'pending' THEN expires_at ELSE updated_at END AS ended_at
			FROM payment_transactions
			WHERE deleted_at IS NULL AND total_amount > 0 AND (
				(payment_status IN ('paid', 'failed', 'expired') AND updated_at > @since)
				OR (payment_status = 'pending' AND expires_at > @since AND expires_at < @closed))
		) b ON b.user_id = d.user_id
		WHERE d.project_id = @project AND b.ended_at > d.created_at
			AND (b.state = 'paid' OR NOT EXISTS (
				SELECT 1 FROM payment_transactions n WHERE n.user_id = b.user_id AND n.created_at > b.created_at AND n.deleted_at IS NULL))
			AND NOT EXISTS (
				SELECT 1 FROM push_sent s WHERE s.token = d.token AND s.key = 'payment:' || b.transaction_id || ':' || b.state)
		ORDER BY b.ended_at`,
		map[string]any{"since": now.Add(-paymentWindow), "closed": now.Add(-expiryGrace), "project": w.project}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]message, len(rows))
	for i, r := range rows {
		m := message{Token: r.Token, Key: "payment:" + r.TransactionID + ":" + r.State, Route: "/club/payment/" + r.TransactionID}
		switch {
		case r.State == "paid" && r.ChangeType == entity.ChangeTypeTokenTopup:
			m.Title, m.Body = "Pembayaran berhasil", fmt.Sprintf("%s token sudah masuk ke saldomu.", thousands(r.TokenTopupAmount))
		case r.State == "paid":
			m.Title, m.Body = "Pembayaran berhasil", fmt.Sprintf("Paket %s kamu sudah aktif.", r.ToPlan)
		case r.State == "failed":
			m.Title, m.Body = "Pembayaran belum berhasil", fmt.Sprintf("Tagihan Rp%s gagal diproses. Buat pesanan baru untuk mencoba lagi.", thousands(r.TotalAmount))
		default:
			m.Title, m.Body = "Tagihan kedaluwarsa", fmt.Sprintf("Tagihan Rp%s sudah lewat batas waktu. Buat pesanan baru kalau masih ingin melanjutkan.", thousands(r.TotalAmount))
		}
		out[i] = m
	}
	return out, nil
}

// plans reminds 7, 3 and 1 days before a paid plan ends, counted in WIB
// calendar days like the app does.
func (w worker) plans(ctx context.Context, now, start time.Time) ([]message, error) {
	var rows []struct {
		Token, PlanName string
		ExpiredAt       time.Time
		Days            int
	}
	err := w.db.WithContext(ctx).Raw(`
		SELECT * FROM (
			SELECT d.token, m.plan_name, m.expired_at, (m.expired_at AT TIME ZONE 'Asia/Jakarta')::date - CAST(@today AS date) AS days
			FROM push_devices d JOIN memberships m ON m.user_id = d.user_id
			WHERE d.project_id = @project AND d.created_at < @start AND m.deleted_at IS NULL AND m.is_active
				AND m.expired_at > @now AND m.plan_name NOT IN ('Standard', 'Starter')
		) x
		WHERE days IN (7, 3, 1) AND NOT EXISTS (
			SELECT 1 FROM push_sent s WHERE s.token = x.token
				AND s.key = 'plan:' || to_char(x.expired_at AT TIME ZONE 'Asia/Jakarta', 'YYYY-MM-DD') || ':' || x.days)`,
		map[string]any{"today": start.Format(dayLayout), "project": w.project, "start": start, "now": now}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]message, len(rows))
	for i, r := range rows {
		end, when := r.ExpiredAt.In(wib), fmt.Sprintf("%d hari lagi", r.Days)
		if r.Days == 1 {
			when = "besok"
		}
		out[i] = message{
			Token: r.Token,
			Key:   fmt.Sprintf("plan:%s:%d", end.Format(dayLayout), r.Days),
			Title: fmt.Sprintf("Paket %s berakhir %s", r.PlanName, when),
			Body:  fmt.Sprintf("Aktif sampai %d %s %d. Perpanjang kalau ingin tetap memakainya.", end.Day(), months[end.Month()-1], end.Year()),
			Route: "/club/status",
		}
	}
	return out, nil
}

// activities sends one notification a day about stages due today or tomorrow,
// by the same rule as "Tenggat terdekat" in the app. Activities edited after
// the day's start wait for the next day: the user just saw the date.
func (w worker) activities(ctx context.Context, now, start time.Time) ([]message, error) {
	today := start.Format(dayLayout)
	key := "activity:" + today
	var rows []struct {
		Token, ID, Name, Stage string
		IsToday                bool
	}
	err := w.db.WithContext(ctx).Raw(`
		SELECT d.token, a.id::text AS id, a.name, s.name AS stage, s.date = CAST(@today AS date) AS is_today
		FROM push_devices d
		JOIN exploration_activities a ON a.user_id = d.user_id AND a.status IN ('planned', 'ongoing') AND a.updated_at < @start
		JOIN exploration_stages s ON s.activity_id = a.id AND s.status = 'waiting' AND s.date IN (CAST(@today AS date), CAST(@today AS date) + 1)
		WHERE d.project_id = @project AND d.created_at < @start
			AND NOT EXISTS (SELECT 1 FROM push_sent x WHERE x.token = d.token AND x.key = @key)
		ORDER BY d.token, s.date, a.created_at, s.position`,
		map[string]any{"today": today, "start": start, "project": w.project, "key": key}).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	when := func(isToday bool) string {
		if isToday {
			return "Hari ini"
		}
		return "Besok"
	}
	var out []message
	for len(rows) > 0 {
		n := 1
		for n < len(rows) && rows[n].Token == rows[0].Token {
			n++
		}
		mine := rows[:n]
		rows = rows[n:]
		first := mine[0]
		m := message{Token: first.Token, Key: key, Title: when(first.IsToday) + ": " + first.Stage, Body: first.Name, Route: "/eksplorasi/" + first.ID}
		if n > 1 {
			days := strings.ToLower(when(first.IsToday))
			if first.IsToday != mine[n-1].IsToday {
				days = "hari ini dan besok"
			}
			m.Title, m.Route = fmt.Sprintf("%d tenggat kegiatan %s", n, days), "/kalender"
			lines := make([]string, 0, 3)
			for _, r := range mine[:min(3, n)] {
				lines = append(lines, fmt.Sprintf("%s: %s (%s)", when(r.IsToday), r.Stage, r.Name))
			}
			m.Body = strings.Join(lines, "\n")
		}
		out = append(out, m)
	}
	return out, nil
}

func thousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}
