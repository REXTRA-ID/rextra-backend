package push

import (
	"context"
	"errors"
	"log"
	"time"

	"rextra-backend/internal/entity"

	"firebase.google.com/go/v4/messaging"
	"gorm.io/gorm"
)

const (
	pollEvery   = 5 * time.Second
	retryEvery  = 30 * time.Second
	sendTimeout = 60 * time.Second
	keepSent    = 60 * 24 * time.Hour
	// lockKey lets one server at a time send, so nobody is told twice.
	lockKey = 7239845602
	// batchSize is the most FCM takes in one call.
	batchSize = 500
)

type result int

const (
	resultSent    result = iota
	resultGone           // the app was removed, or the token is another project's
	resultRefused        // retrying cannot help
	resultRetry
)

type sender interface {
	// Send returns one result per message.
	Send(ctx context.Context, ms []message) ([]result, error)
}

type fcm struct{ client *messaging.Client }

func (f fcm) Send(ctx context.Context, ms []message) ([]result, error) {
	out := make([]*messaging.Message, len(ms))
	ttl := 12 * time.Hour
	for i, m := range ms {
		out[i] = &messaging.Message{
			Token:        m.Token,
			Notification: &messaging.Notification{Title: m.Title, Body: m.Body},
			Data:         map[string]string{"route": m.Route},
			Android: &messaging.AndroidConfig{
				Priority: "high",
				TTL:      &ttl,
				// The same tag replaces: a repeat after a crash is not a second
				// notification.
				Notification: &messaging.AndroidNotification{Tag: m.Key, ChannelID: "kabar"},
			},
		}
	}
	res, err := f.client.SendEach(ctx, out)
	if err != nil {
		return nil, err
	}
	results := make([]result, len(ms))
	for i, r := range res.Responses {
		switch {
		case r.Success:
		case messaging.IsUnregistered(r.Error), messaging.IsSenderIDMismatch(r.Error):
			results[i] = resultGone
		case messaging.IsInvalidArgument(r.Error):
			log.Printf("[PUSH] refused %s: %v", ms[i].Key, r.Error)
			results[i] = resultRefused
		default:
			log.Printf("[PUSH] %s: %v", ms[i].Key, r.Error)
			results[i] = resultRetry
		}
	}
	return results, nil
}

type worker struct {
	db      *gorm.DB
	sender  sender
	project string
}

func (w worker) run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := w.lead(ctx); err != nil && ctx.Err() == nil {
			log.Printf("[PUSH] paused: %v", err)
		}
		sleep(ctx, retryEvery)
	}
}

// lead sends what is due while this server holds the lock.
func (w worker) lead(ctx context.Context) error {
	return w.db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		var ok bool
		if err := conn.Raw("SELECT pg_try_advisory_lock(?)", int64(lockKey)).Scan(&ok).Error; err != nil || !ok {
			return err
		}
		defer conn.WithContext(context.Background()).Exec("SELECT pg_advisory_unlock(?)", int64(lockKey))
		if err := conn.Exec("DELETE FROM push_sent WHERE sent_at < ?", time.Now().Add(-keepSent)).Error; err != nil {
			return err
		}
		w := worker{conn, w.sender, w.project}
		for ctx.Err() == nil {
			if err := w.tick(ctx, time.Now()); err != nil {
				return err
			}
			sleep(ctx, pollEvery)
		}
		return nil
	})
}

// tick works out what is due at now from the current data and sends what each
// phone did not get yet. There is no queue, so a reminder that is no longer
// true (plan renewed, stage finished) is never sent late.
func (w worker) tick(ctx context.Context, now time.Time) error {
	due, err := w.due(ctx, now)
	if err != nil {
		return err
	}
	var failed error
	for len(due) > 0 {
		batch := due[:min(batchSize, len(due))]
		due = due[len(batch):]
		sendCtx, cancel := context.WithTimeout(ctx, sendTimeout)
		results, err := w.sender.Send(sendCtx, batch)
		cancel()
		if err != nil {
			return err
		}
		for i, m := range batch {
			switch results[i] {
			case resultRetry:
				failed = errors.New("some notifications were not accepted yet")
			case resultGone:
				err = w.db.WithContext(ctx).Where("token = ?", m.Token).Delete(&entity.PushDevice{}).Error
			default:
				// Skipped when the phone was turned off meanwhile.
				err = w.db.WithContext(ctx).Exec(`INSERT INTO push_sent (token, key, sent_at)
					SELECT token, ?, ? FROM push_devices WHERE token = ? ON CONFLICT DO NOTHING`, m.Key, now, m.Token).Error
			}
			if err != nil {
				return err
			}
		}
	}
	return failed
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
