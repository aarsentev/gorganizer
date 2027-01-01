package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Classroom keeps private course IDs and display names out of the shared config.
type Classroom struct {
	Enabled    bool              `yaml:"enabled"`
	Courses    map[string]string `yaml:"courses"`
	Path       string            `yaml:"-"`
	ClientFile string            `yaml:"-"`
	TokenFile  string            `yaml:"-"`
}

// LoadClassroom is independent of the Telegram and Calendar settings.
// The default file is optional. An explicitly configured path must exist.
func LoadClassroom() (Classroom, error) {
	path := os.Getenv("CLASSROOM_CONFIG")
	optional := path == ""
	if optional {
		path = "secrets/classroom.yaml"
	}
	dir := filepath.Dir(path)
	c := Classroom{
		Path:       path,
		ClientFile: filepath.Join(dir, "classroom-client.json"),
		TokenFile:  filepath.Join(dir, "classroom-token.json"),
	}
	data, err := os.ReadFile(path)
	if optional && errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return Classroom{}, fmt.Errorf("%s: %w", path, err)
	}
	if c.Enabled && len(c.Courses) == 0 {
		return Classroom{}, fmt.Errorf("%s: select at least one Classroom course or set enabled to false", path)
	}
	for id, name := range c.Courses {
		if id == "" || strings.TrimSpace(id) != id || strings.TrimSpace(name) == "" {
			return Classroom{}, fmt.Errorf("%s: invalid Classroom course ID or name", path)
		}
	}
	return c, nil
}

// Save writes only the local course selection. Secrets stay in separate files.
func (c Classroom) Save() error {
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(c.Path), ".classroom-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), c.Path)
}
