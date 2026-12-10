// Первый шаг подключения Classroom: прочитать настройки OAuth из JSON.
// Запуск из корня проекта: go run ./cmd/classroom-auth
// Вход через браузер и получение токенов будут следующим шагом.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"

	"golang.org/x/oauth2"
)

func main() {
	path := flag.String("credentials", "secrets/classroom-client.json", "Путь к JSON OAuth-клиента Classroom")
	flag.Parse()

	cfg, err := loadOAuthConfig(*path)
	if err != nil {
		log.Fatal(err)
	}

	// Содержимое credentials не выводим: достаточно проверить число разрешений.
	fmt.Printf("Конфигурация OAuth прочитана. Разрешений: %d\n", len(cfg.Scopes))
}

// loadOAuthConfig читает файл и возвращает настройки для доступа только к Classroom.
// Эта функция работает локально: она ещё не обращается к Google.
func loadOAuthConfig(path string) (*oauth2.Config, error) {
	// TODO 1: прочитай файл path с помощью os.ReadFile.
	// При ошибке верни nil и ошибку с пояснением через fmt.Errorf и %w.

	// TODO 2: передай байты в google.ConfigFromJSON из golang.org/x/oauth2/google.
	// Передай также два разрешения из google.golang.org/api/classroom/v1:
	// classroom.ClassroomCoursesReadonlyScope и classroom.ClassroomCourseworkMeReadonlyScope.

	// TODO 3: обработай ошибку разбора JSON и верни конфигурацию.
	// После реализации удали эту заглушку и ненужный импорт errors.
	return nil, errors.New("TODO: реализуй loadOAuthConfig")
}
