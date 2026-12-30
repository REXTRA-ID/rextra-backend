// Package gcloud opens a Firebase project with its own service account key.
package gcloud

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	firebase "firebase.google.com/go/v4"
	"google.golang.org/api/option"
)

// App opens project with the key in the first of keyEnvs that is set. Without
// a key it uses the default Google credentials (Cloud Run). A key of another
// project is refused: tokens and messages would silently go nowhere. An empty
// project takes the key's own.
func App(ctx context.Context, project string, keyEnvs ...string) (*firebase.App, error) {
	var opts []option.ClientOption
	for _, name := range keyEnvs {
		key := os.Getenv(name)
		if key == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(key)
		if err != nil {
			return nil, errors.New(name + " is not base64")
		}
		var sa struct {
			ProjectID string `json:"project_id"`
		}
		if err := json.Unmarshal(raw, &sa); err != nil {
			return nil, errors.New(name + " is not a service account")
		}
		if project != "" && sa.ProjectID != project {
			return nil, fmt.Errorf("%s belongs to %q, not %q", name, sa.ProjectID, project)
		}
		opts = append(opts, option.WithCredentialsJSON(raw))
		break
	}
	return firebase.NewApp(ctx, &firebase.Config{ProjectID: project}, opts...)
}
