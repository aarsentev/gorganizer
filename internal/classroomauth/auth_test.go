package classroomauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"google.golang.org/api/classroom/v1"
)

func TestBrowserLoginAndRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	clientPath := filepath.Join(dir, "client.json")
	path := filepath.Join(dir, "token.json")
	if err := os.WriteFile(clientPath, []byte(`{"installed":{"client_id":"test","client_secret":"secret"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadOAuthConfig(clientPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Scopes) != 2 {
		t.Fatal("expected only Classroom permissions by default")
	}

	// The fake browser sends Google's redirect to the real loopback listener.
	requests := make(chan url.Values, 1)
	granted := classroom.ClassroomCoursesReadonlyScope + " " + classroom.ClassroomStudentSubmissionsMeReadonlyScope
	open := func(ctx context.Context, authURL string) error {
		u, err := url.Parse(authURL)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		redirect := q.Get("redirect_uri")
		if !strings.HasPrefix(redirect, "http://127.0.0.1:") || q.Get("state") == "" ||
			q.Get("access_type") != "offline" || q.Get("code_challenge_method") != "S256" ||
			q.Get("scope") != strings.Join(cfg.Scopes, " ") {
			t.Fatal("invalid authorization request")
		}
		requests <- q
		req, err := http.NewRequestWithContext(ctx, "GET", redirect+"?code=test&state="+q.Get("state"), nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("callback status %d", resp.StatusCode)
		}
		return nil
	}

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.FormValue("grant_type") {
		case "authorization_code":
			q := <-requests
			if r.FormValue("code") != "test" || r.FormValue("redirect_uri") != q.Get("redirect_uri") ||
				oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != q.Get("code_challenge") {
				t.Error("code exchange does not match the authorization request")
			}
			fmt.Fprintf(w, `{"access_token":"first","refresh_token":"refresh","expires_in":3600,"scope":%q}`, granted)
		case "refresh_token":
			if r.FormValue("refresh_token") != "refresh" {
				t.Error("missing refresh token")
			}
			io.WriteString(w, `{"access_token":"second","expires_in":3600}`)
		default:
			t.Error("unexpected grant type")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer endpoint.Close()
	cfg.Endpoint.TokenURL = endpoint.URL
	if _, err := authorize(ctx, cfg, path, false, open); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Errorf("token permissions %o", info.Mode().Perm())
	}

	noBrowser := func(context.Context, string) error {
		t.Fatal("unexpected browser login")
		return nil
	}
	token, err := authorize(ctx, cfg, path, false, noBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if token.AccessToken != "first" {
		t.Fatal("expected the cached access token")
	}
	saved := readSaved(t, path)
	if saved.AccessToken != "first" || saved.RefreshToken != "refresh" {
		t.Fatal("expected original token")
	}
	saved.Expiry = time.Now().Add(-time.Hour)
	if err := saveToken(path, &saved); err != nil {
		t.Fatal(err)
	}
	token, err = authorize(ctx, cfg, path, false, noBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if token.AccessToken != "second" {
		t.Fatal("expected the refreshed access token")
	}
	saved = readSaved(t, path)
	if saved.AccessToken != "second" || saved.RefreshToken != "refresh" {
		t.Fatal("expected fresh access token and preserved refresh token")
	}

	// A request for additional access must not replace a working token
	// when the user only approves the original Classroom permissions.
	cfg.Scopes = append(cfg.Scopes, "extra")
	if _, err := authorize(ctx, cfg, path, false, open); err == nil || !strings.Contains(err.Error(), "extra") {
		t.Fatal("accepted partial permissions")
	}
	if readSaved(t, path).AccessToken != "second" {
		t.Fatal("partial permissions replaced the previous token")
	}
}

func readSaved(t *testing.T, path string) savedToken {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved savedToken
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestCallbackRejectsWrongStateBeforeDenial(t *testing.T) {
	codes := make(chan string, 1)
	handler := callbackHandler("expected", codes)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/?state=wrong&code=test", nil))
	if w.Code != http.StatusBadRequest || len(codes) != 0 {
		t.Fatal("wrong state must not finish login")
	}
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/?state=expected&error=access_denied", nil))
	if len(codes) != 1 || <-codes != "" {
		t.Fatal("expected sign-in refusal")
	}
}

func TestRejectedRefreshPreservesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token.json")
	saved := savedToken{ClientID: "test", Token: oauth2.Token{RefreshToken: "refresh"}}
	if err := saveToken(path, &saved); err != nil {
		t.Fatal(err)
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":"invalid_grant","error_description":"private details"}`)
	}))
	defer endpoint.Close()
	cfg := &oauth2.Config{ClientID: "test", Endpoint: oauth2.Endpoint{TokenURL: endpoint.URL}}
	_, err := authorize(t.Context(), cfg, path, false, nil)
	if err == nil || !strings.Contains(err.Error(), "-reauth") || strings.Contains(err.Error(), "private") {
		t.Fatal("expected a safe sign-in hint")
	}
	if readSaved(t, path).RefreshToken != "refresh" {
		t.Fatal("saved token changed after failed refresh")
	}
}
