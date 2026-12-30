// Package realtime mirrors payment status and token balance to Firestore so
// the app can react at once. PostgreSQL stays the source of truth: the app
// treats a document change as a signal and reads the details from this API.
package realtime

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"cloud.google.com/go/firestore"
	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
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
	var opts []option.ClientOption
	// Google login may use another Firebase project, so Firestore can have its
	// own key.
	name := "FIRESTORE_SERVICE_ACCOUNT_KEY"
	if os.Getenv(name) == "" {
		name = "FIREBASE_SERVICE_ACCOUNT_KEY"
	}
	if key := os.Getenv(name); key != "" {
		raw, err := base64.StdEncoding.DecodeString(key)
		if err != nil {
			return "", nil, nil, errors.New(name + " is not base64")
		}
		var sa struct {
			ProjectID string `json:"project_id"`
		}
		if err := json.Unmarshal(raw, &sa); err != nil {
			return "", nil, nil, errors.New(name + " is not a service account")
		}
		// A session token signed for another project is refused by the app.
		if sa.ProjectID != project {
			return "", nil, nil, fmt.Errorf("%s belongs to %q, not %q", name, sa.ProjectID, project)
		}
		opts = append(opts, option.WithCredentialsJSON(raw))
	}
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: project}, opts...)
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
