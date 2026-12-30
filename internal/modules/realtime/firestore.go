// Package realtime mirrors payment status and token balance to Firestore so
// the app can react at once. PostgreSQL stays the source of truth: the app
// treats a document change as a signal and reads the details from this API.
package realtime

import (
	"context"
	"errors"
	"os"

	"rextra-backend/internal/pkg/gcloud"

	"cloud.google.com/go/firestore"
	"firebase.google.com/go/v4/auth"
)

type firestoreStore struct{ client *firestore.Client }

func (s firestoreStore) Set(ctx context.Context, path string, data map[string]any) error {
	_, err := s.client.Doc(path).Set(ctx, data)
	return err
}

func (s firestoreStore) Delete(ctx context.Context, path string) error {
	_, err := s.client.Doc(path).Delete(ctx)
	return err
}

var errDisabled = errors.New("FIRESTORE_PROJECT_ID not set")

// connect opens Firestore and Firebase Auth for FIRESTORE_PROJECT_ID. Without
// a service account key it uses the default Google credentials (Cloud
// Run). The *_EMULATOR_HOST variables are honoured by the SDKs.
func connect(ctx context.Context) (string, store, *auth.Client, error) {
	project := os.Getenv("FIRESTORE_PROJECT_ID")
	if project == "" {
		return "", nil, nil, errDisabled
	}
	// Google login may use another Firebase project, so Firestore can have its
	// own key.
	app, err := gcloud.App(ctx, project, "FIRESTORE_SERVICE_ACCOUNT_KEY", "FIREBASE_SERVICE_ACCOUNT_KEY")
	if err != nil {
		return "", nil, nil, err
	}
	authClient, err := app.Auth(ctx)
	if err != nil {
		return "", nil, nil, err
	}
	client, err := app.Firestore(ctx)
	if err != nil {
		return "", nil, nil, err
	}
	return project, firestoreStore{client}, authClient, nil
}
