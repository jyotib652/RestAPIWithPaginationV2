package logger

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
)

func TestInit(t *testing.T) {
	origLevel := zerolog.GlobalLevel()
	t.Cleanup(func() {
		zerolog.SetGlobalLevel(origLevel)
	})

	tests := []struct {
		name      string
		env       string
		levelStr  string
		wantLevel zerolog.Level
	}{
		{name: "development debug console writer", env: "development", levelStr: "debug", wantLevel: zerolog.DebugLevel},
		{name: "production warn json writer", env: "production", levelStr: "warn", wantLevel: zerolog.WarnLevel},
		{name: "invalid level falls back to info", env: "production", levelStr: "not-a-level", wantLevel: zerolog.InfoLevel},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			Init(tc.env, tc.levelStr)
			assert.Equal(t, tc.wantLevel, zerolog.GlobalLevel())
		})
	}
}
