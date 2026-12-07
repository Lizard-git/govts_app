package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

type fileConfig struct {
	Server   *string `json:"server"`
	Sessions *int    `json:"sessions"`
	Speakers *int    `json:"speakers"`
}

func applyConfig(path string, flags *flag.FlagSet, opts *options) error {
	explicit := make(map[string]bool)
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) && !explicit["config"] {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open voice-load config %q: %w", path, err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var config *fileConfig
	if err := decoder.Decode(&config); err != nil {
		return fmt.Errorf("decode voice-load config %q: %w", path, err)
	}
	if config == nil {
		return fmt.Errorf("voice-load config %q must be a JSON object", path)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("multiple JSON values are not allowed")
		}
		return fmt.Errorf("decode voice-load config %q trailing data: %w", path, err)
	}

	if !explicit["server"] && config.Server != nil {
		opts.server = *config.Server
	}
	if !explicit["sessions"] && config.Sessions != nil {
		opts.sessions = *config.Sessions
	}
	if !explicit["speakers"] && config.Speakers != nil {
		opts.speakers = *config.Speakers
	}
	return nil
}
