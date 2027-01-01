package classroomauth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"time"

	"golang.org/x/oauth2"
)

type browserOpener func(context.Context, string) error

func openBrowser(ctx context.Context, url string) error {
	fmt.Println("Opening Google sign-in in your browser...")
	switch runtime.GOOS {
	case "darwin":
		return exec.CommandContext(ctx, "open", url).Run()
	case "windows":
		return exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", url).Run()
	default:
		return exec.CommandContext(ctx, "xdg-open", url).Run()
	}
}

// browserLogin uses a new loopback port, state and PKCE verifier for each login.
func browserLogin(ctx context.Context, cfg oauth2.Config, open browserOpener) (*oauth2.Token, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen for Google sign-in: %w", err)
	}
	cfg.RedirectURL = "http://" + listener.Addr().String() + "/"
	state, verifier := rand.Text(), oauth2.GenerateVerifier()
	codes := make(chan string, 1)
	server := &http.Server{Handler: callbackHandler(state, codes), ReadHeaderTimeout: 5 * time.Second}
	defer func() {
		shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
		}
	}()
	stopped := make(chan error, 1)
	go func() { stopped <- server.Serve(listener) }()

	url := cfg.AuthCodeURL(state, oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("prompt", "consent"), oauth2.S256ChallengeOption(verifier))
	if err := open(ctx, url); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "Open this URL in a browser on this computer:", url)
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-stopped:
		return nil, fmt.Errorf("Google sign-in listener: %w", err)
	case code := <-codes:
		if code == "" {
			return nil, errors.New("Google sign-in was declined or failed")
		}
		return cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	}
}

func callbackHandler(state string, codes chan<- string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		q := r.URL.Query()
		if r.Method != http.MethodGet || q.Get("state") != state {
			http.Error(w, "Invalid sign-in request.", http.StatusBadRequest)
			return
		}
		code := q.Get("code")
		if q.Has("error") {
			code = ""
		}
		select {
		case codes <- code:
			io.WriteString(w, "You can close this tab. Check the terminal for the sign-in result.")
		default:
			http.Error(w, "Sign-in already received.", http.StatusConflict)
		}
	})
	return mux
}
