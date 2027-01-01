// Command classroom-auth obtains Google Classroom tokens and optionally lists coursework.
// It runs independently of the Telegram bot and Google Calendar integration.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"time"

	"go-organizer/internal/classroom"
	"go-organizer/internal/classroomauth"
)

func main() {
	path := flag.String("credentials", "secrets/classroom-client.json", "Path to the Classroom OAuth client JSON file")
	tokenPath := flag.String("token", "secrets/classroom-token.json", "Path to the saved Classroom token")
	driveAccess := flag.Bool("drive", false, "Also request read access to Google Drive for downloading attachments")
	reauth := flag.Bool("reauth", false, "Sign in again, even if a saved token is available")
	list := flag.Bool("list", false, "List active courses, published assignments and your submission states")
	courses := flag.Bool("courses", false, "List active course IDs and names without reading assignments")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	httpClient, err := classroomauth.Login(ctx, *path, *tokenPath, *driveAccess, *reauth)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Classroom token ready at %s\n", *tokenPath)
	if *list || *courses {
		client, err := classroom.New(ctx, httpClient)
		if err != nil {
			log.Fatal(err)
		}
		if err := listClassroom(ctx, client, os.Stdout, *list); err != nil {
			log.Fatal(classroomauth.TokenError(err))
		}
	}
}
