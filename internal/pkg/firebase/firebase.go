package myfirebase

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"os"

	"io"

	"rextra-backend/internal/pkg/gcloud"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"
)

type (
	Firebase struct {
		App   *firebase.App
		Error error
	}

	GoogleProfile struct {
		PhoneNumbers []struct {
			Value string `json:"value"`
		} `json:"phoneNumbers"`
	}
)

func New() Firebase {
	firebaseConfigBase64 := os.Getenv("FIREBASE_SERVICE_ACCOUNT_KEY")
	if firebaseConfigBase64 == "" {
		log.Fatalf("FIREBASE_SERVICE_ACCOUNT_KEY environment variable is not set")
	}

	firebaseConfigJSON, err := base64.StdEncoding.DecodeString(firebaseConfigBase64)
	if err != nil {
		log.Fatalln(err.Error())
	}

	opt := option.WithCredentialsJSON(firebaseConfigJSON)
	app, err := firebase.NewApp(context.Background(), nil, opt)
	if err != nil {
		log.Fatalln(err.Error())
	}

	return Firebase{App: app}
}

// OptionalAuthClient returns the Firebase auth client, or nil when neither
// FIREBASE_SERVICE_ACCOUNT_KEY nor FIREBASE_PROJECT_ID is set, so local runs
// work without Firebase. On Google Cloud the project alone is enough.
func OptionalAuthClient() (*auth.Client, error) {
	if os.Getenv("FIREBASE_SERVICE_ACCOUNT_KEY") == "" {
		project := os.Getenv("FIREBASE_PROJECT_ID")
		if project == "" {
			return nil, nil
		}
		app, err := gcloud.App(context.Background(), project)
		if err != nil {
			return nil, err
		}
		return app.Auth(context.Background())
	}
	return New().GetClient()
}

func (f Firebase) GetClient() (*auth.Client, error) {
	authClient, err := f.App.Auth(context.Background())
	if err != nil {
		return nil, err
	}

	return authClient, nil
}

func (f Firebase) MustGetClient() *auth.Client {
	authClient, err := f.App.Auth(context.Background())
	if err != nil {
		log.Fatalln(err.Error())
	}

	return authClient
}

func GetGooglePhoneNumber(accessToken string) (string, error) {
	url := "https://people.googleapis.com/v1/people/me?personFields=phoneNumbers"
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var profile GoogleProfile
	json.Unmarshal(body, &profile)

	if len(profile.PhoneNumbers) > 0 {
		return profile.PhoneNumbers[0].Value, nil
	}
	return "", nil
}
