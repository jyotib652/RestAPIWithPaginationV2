package logger

import (
	"io"
	"os"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Init configures the global zerolog logger based on environment and log level.
func Init(env, levelStr string) {
	zerolog.TimeFieldFormat = time.RFC3339

	level, err := zerolog.ParseLevel(levelStr)
	if err != nil {
		level = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(level)

	var output io.Writer = os.Stdout
	if env == "development" {
		// Human-readable, colorized output for local laptop development
		output = zerolog.ConsoleWriter{
			Out:        os.Stdout,
			TimeFormat: time.Kitchen,
		}
	}

	// Overwrites zerolog's default global Logger instance (which normally writes plain JSON to os.Stderr without timestamps).
	// Because you reassign this global variable, any package in your app that imports github.com/rs/zerolog/log and calls log.Info() or log.Error() will automatically inherit these settings
	log.Logger = zerolog.New(output).
		With().
		Timestamp().
		Str("service", "rest-api-pagination").
		Logger()
}
