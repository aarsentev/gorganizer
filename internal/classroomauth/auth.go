// Package classroomauth shares saved Google credentials between the CLI and the bot.
package classroomauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	classroomapi "google.golang.org/api/classroom/v1"
	"google.golang.org/api/drive/v3"
)

// Login may open a browser and is only used by the interactive command.
func Login(ctx context.Context, credentials, path string, driveAccess, reauth bool) (*http.Client, error) {
	cfg, err := loadOAuthConfig(credentials)
	if err != nil {
		return nil, err
	}
	if driveAccess {
		cfg.Scopes = append(cfg.Scopes, drive.DriveReadonlyScope)
	}
	return httpClient(ctx, cfg, path, reauth, openBrowser)
}

// SavedClient refreshes an expired token without opening a browser.
func SavedClient(ctx context.Context, credentials, path string) (*http.Client, error) {
	cfg, err := loadOAuthConfig(credentials)
	if err != nil {
		return nil, err
	}
	return httpClient(ctx, cfg, path, false, nil)
}

func httpClient(ctx context.Context, cfg *oauth2.Config, path string, reauth bool, open browserOpener) (*http.Client, error) {
	token, err := authorize(ctx, cfg, path, reauth, open)
	if err != nil {
		return nil, err
	}
	return cfg.Client(ctx, token), nil
}

// loadOAuthConfig accepts a Desktop app client. The local listener supplies
// the redirect URL, and the OAuth library supplies Google's endpoints.
func loadOAuthConfig(path string) (*oauth2.Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read OAuth credentials %q: %w", path, err)
	}

	var client struct {
		Installed struct {
			ID     string `json:"client_id"`
			Secret string `json:"client_secret"`
		} `json:"installed"`
	}
	if err := json.Unmarshal(data, &client); err != nil {
		return nil, fmt.Errorf("parse OAuth credentials: %w", err)
	}
	if client.Installed.ID == "" || client.Installed.Secret == "" {
		return nil, errors.New("expected Google OAuth credentials for a Desktop app")
	}
	return &oauth2.Config{
		ClientID:     client.Installed.ID,
		ClientSecret: client.Installed.Secret,
		Endpoint:     google.Endpoint,
		Scopes: []string{
			classroomapi.ClassroomCoursesReadonlyScope,
			classroomapi.ClassroomCourseworkMeReadonlyScope,
		},
	}, nil
}
