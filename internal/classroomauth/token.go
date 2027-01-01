package classroomauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/oauth2"
	"google.golang.org/api/classroom/v1"
)

// Keep the standard oauth2.Token fields at the top level for the bot.
type savedToken struct {
	oauth2.Token
	ClientID string   `json:"client_id"`
	Scopes   []string `json:"scopes"`
}

// authorize reuses a matching token, refreshes it on expiry, or starts a new login.
func authorize(ctx context.Context, cfg *oauth2.Config, path string, reauth bool, open browserOpener) (*oauth2.Token, error) {
	saved, err := loadToken(path)
	if err != nil {
		return nil, err
	}

	var token *oauth2.Token
	switch {
	case reauth || saved == nil || saved.ClientID != cfg.ClientID || missingScope(saved.Scopes, cfg.Scopes) != "":
		if open == nil {
			return nil, errors.New("no matching Classroom token, run classroom-auth first")
		}
		token, err = browserLogin(ctx, *cfg, open)
		saved = &savedToken{ClientID: cfg.ClientID, Scopes: cfg.Scopes}
	case saved.Valid():
		return &saved.Token, nil
	default:
		token, err = cfg.TokenSource(ctx, &saved.Token).Token()
	}
	if err != nil {
		return nil, TokenError(err)
	}
	if token.RefreshToken == "" {
		return nil, errors.New("Google did not return a refresh token, retry with -reauth")
	}
	if scope, ok := token.Extra("scope").(string); ok {
		saved.Scopes = strings.Fields(scope)
	}
	if missing := missingScope(saved.Scopes, cfg.Scopes); missing != "" {
		return nil, fmt.Errorf("missing Google permission %s, token not saved", missing)
	}
	saved.Token = *token
	if err := saveToken(path, saved); err != nil {
		return nil, err
	}
	return token, nil
}

// TokenError hides potentially sensitive OAuth response bodies.
func TokenError(err error) error {
	var response *oauth2.RetrieveError
	if !errors.As(err, &response) {
		return err
	}
	if response.ErrorCode == "invalid_grant" {
		return errors.New("Google rejected the grant, sign in again with -reauth")
	}
	return fmt.Errorf("Google rejected the token request (HTTP %d)", response.Response.StatusCode)
}

func loadToken(path string) (*savedToken, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read Classroom token: %w", err)
	}
	var saved savedToken
	if json.Unmarshal(data, &saved) != nil || saved.RefreshToken == "" {
		return nil, fmt.Errorf("invalid Classroom token file %q, refusing to overwrite it", path)
	}
	return &saved, nil
}

func missingScope(granted, required []string) string {
	for _, scope := range required {
		// Google can return the student-submissions name for the same
		// read-only permission to view one's own coursework and grades.
		if scope == classroom.ClassroomCourseworkMeReadonlyScope &&
			slices.Contains(granted, classroom.ClassroomStudentSubmissionsMeReadonlyScope) {
			continue
		}
		if !slices.Contains(granted, scope) {
			return scope
		}
	}
	return ""
}

// CreateTemp gives the new file mode 0600. Rename replaces the old token
// only after the entire new token has been written and closed.
func saveToken(path string, token *savedToken) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create token directory: %w", err)
	}
	f, err := os.CreateTemp(dir, ".classroom-token-*")
	if err != nil {
		return fmt.Errorf("create temporary token: %w", err)
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(token)
	closeErr := f.Close()
	if err := errors.Join(err, closeErr); err != nil {
		return fmt.Errorf("write Classroom token: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("replace Classroom token: %w", err)
	}
	return nil
}
