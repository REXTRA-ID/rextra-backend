package realtime

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"rextra-backend/internal/entity"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"
)

const (
	topicWallet  = "wallet"
	topicPayment = "payment"

	batchSize    = 100
	writeTimeout = 10 * time.Second
	pollEvery    = time.Second
	retryEvery   = 15 * time.Second
	// lockKey lets one server at a time write to Firestore, so an older value
	// can never land after a newer one.
	lockKey = 7239845601
)

type store interface {
	Set(ctx context.Context, path string, data map[string]any) error
	Delete(ctx context.Context, path string) error
}

type change struct {
	Topic    string
	EntityID string
	UserID   string
	Version  int64
}

type worker struct {
	db    *gorm.DB
	store store
}

// run mirrors changes until ctx ends. Errors are logged and retried; the
// changes stay queued in PostgreSQL.
func (w worker) run(ctx context.Context) {
	for ctx.Err() == nil {
		if err := w.lead(ctx); err != nil && ctx.Err() == nil {
			log.Printf("[REALTIME] paused: %v", err)
		}
		sleep(ctx, retryEvery)
	}
}

// lead works through the queue while this server holds the lock.
func (w worker) lead(ctx context.Context) error {
	return w.db.WithContext(ctx).Connection(func(conn *gorm.DB) error {
		var ok bool
		if err := conn.Raw("SELECT pg_try_advisory_lock(?)", int64(lockKey)).Scan(&ok).Error; err != nil || !ok {
			return err
		}
		defer conn.WithContext(context.Background()).Exec("SELECT pg_advisory_unlock(?)", int64(lockKey))
		for ctx.Err() == nil {
			n, err := worker{conn, w.store}.drain(ctx)
			if err != nil {
				return err
			}
			if n < batchSize {
				sleep(ctx, pollEvery)
			}
		}
		return nil
	})
}

// drain mirrors one batch. No transaction is open during a Firestore call, so
// a slow network never blocks a payment.
func (w worker) drain(ctx context.Context) (int, error) {
	var changes []change
	if err := w.db.WithContext(ctx).Raw(
		"SELECT topic, entity_id, user_id, version FROM realtime_outbox ORDER BY version LIMIT ?", batchSize,
	).Scan(&changes).Error; err != nil {
		return 0, err
	}
	for _, c := range changes {
		err := w.mirror(ctx, c)
		if status.Code(err) == codes.InvalidArgument {
			// Retrying cannot help and would hold up every later change.
			log.Printf("[REALTIME] dropped %s %s: %v", c.Topic, c.EntityID, err)
		} else if err != nil {
			return 0, fmt.Errorf("%s: %w", c.Topic, err)
		}
		// A newer change keeps the row: its version differs.
		if err := w.db.WithContext(ctx).Exec(
			"DELETE FROM realtime_outbox WHERE topic = ? AND entity_id = ? AND version = ?", c.Topic, c.EntityID, c.Version,
		).Error; err != nil {
			return 0, err
		}
	}
	return len(changes), nil
}

func (w worker) mirror(ctx context.Context, c change) error {
	path, data, err := w.document(ctx, c)
	if err != nil || path == "" {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if data == nil {
		return w.store.Delete(ctx, path)
	}
	data["updated_at"] = firestore.ServerTimestamp
	return w.store.Set(ctx, path, data)
}

// document returns the path and the current content, or nil content when the
// row or its owner's account is gone. Only what the app needs as a signal is mirrored.
func (w worker) document(ctx context.Context, c change) (string, map[string]any, error) {
	db := w.db.WithContext(ctx)
	switch c.Topic {
	case topicWallet:
		path := "users/" + c.UserID + "/live/wallet"
		var row entity.TokenWallet
		err := db.Select("balance").Where("user_id = ?", c.UserID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return path, nil, nil
		}
		return path, map[string]any{"balance": row.Balance}, err
	case topicPayment:
		if strings.Contains(c.EntityID, "/") {
			return "", nil, nil
		}
		path := "users/" + c.UserID + "/payments/" + c.EntityID
		var row entity.PaymentTransactions
		err := db.Select("payment_status").Where("transaction_id = ? AND user_id IN (SELECT id FROM users)", c.EntityID).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return path, nil, nil
		}
		return path, map[string]any{"status": string(row.PaymentStatus)}, err
	}
	return "", nil, nil
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
