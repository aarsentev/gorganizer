package moodgrid

import (
	"fmt"
	"time"
)

type gridTexts struct {
	title, subtitle string
	weekdays        [7]string // Monday first, like the grid rows
	months          [12]string
	ratings         [5]string
	noEntry, future string
}

func textsFor(lang string, year int, today time.Time, count int) gridTexts {
	if lang == "fr" {
		months := [12]string{"janv.", "févr.", "mars", "avr.", "mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."}
		recorded := "jours renseignés"
		if count <= 1 {
			recorded = "jour renseigné"
		}
		return gridTexts{
			title:    fmt.Sprintf("Humeur · %d", year),
			subtitle: fmt.Sprintf("%d %s · Au %02d %s %d", count, recorded, today.Day(), months[today.Month()-1], today.Year()),
			weekdays: [7]string{"lun.", "mar.", "mer.", "jeu.", "ven.", "sam.", "dim."},
			months:   months,
			ratings:  [5]string{"1  Très mauvaise", "2  Mauvaise", "3  Moyenne", "4  Bonne", "5  Excellente"},
			noEntry:  "Non renseigné", future: "À venir",
		}
	}
	// Other languages keep the original English image labels until translated.
	return gridTexts{
		title:    fmt.Sprintf("Mood · %d", year),
		subtitle: fmt.Sprintf("%d days recorded · As of %s", count, today.Format("02 Jan 2006")),
		weekdays: [7]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"},
		months:   [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
		ratings:  [5]string{"1  Very low", "2  Low", "3  Okay", "4  Good", "5  Great"},
		noEntry:  "No entry", future: "Future",
	}
}
