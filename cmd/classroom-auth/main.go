// Command classroom-auth loads OAuth client configuration for Google Classroom.
// It runs independently of the Telegram bot and Google Calendar integration.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"

	"golang.org/x/oauth2"
)

// main reads command-line options and reports whether configuration loading succeeded.
func main() {
	path := flag.String("credentials", "secrets/classroom-client.json", "Path to the Classroom OAuth client JSON file")
	flag.Parse()

	cfg, err := loadOAuthConfig(*path)
	if err != nil {
		log.Fatal(err)
	}

	fmt.Printf("OAuth configuration loaded. Scopes: %d\n", len(cfg.Scopes))
}

// loadOAuthConfig reads a client credentials file and returns OAuth configuration
// with read-only access to courses and the user's own coursework.
// It returns an error if the file cannot be read or parsed.
// Loading configuration does not contact Google or obtain access tokens.
func loadOAuthConfig(path string) (*oauth2.Config, error) {
	return nil, errors.New("OAuth configuration loading is not implemented")
}
