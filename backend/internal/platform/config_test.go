package platform

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/caarlos0/env/v11"
)

func TestLoadConfig(t *testing.T) {
	const dsn = "postgres://u:p@localhost:5432/db"
	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "defaults",
			env:  map[string]string{"DATABASE_URL": dsn},
			want: Config{HTTPAddr: ":8080", DatabaseURL: dsn, LogLevel: slog.LevelInfo, LogFormat: "json", ShutdownTimeout: 10 * time.Second},
		},
		{
			name: "overrides",
			env: map[string]string{
				"DATABASE_URL": dsn, "HTTP_ADDR": "127.0.0.1:9000", "LOG_LEVEL": "debug",
				"LOG_FORMAT": "text", "SHUTDOWN_TIMEOUT": "3s",
			},
			want: Config{HTTPAddr: "127.0.0.1:9000", DatabaseURL: dsn, LogLevel: slog.LevelDebug, LogFormat: "text", ShutdownTimeout: 3 * time.Second},
		},
		{name: "database url missing", env: map[string]string{}, wantErr: "DATABASE_URL"},
		{name: "database url empty", env: map[string]string{"DATABASE_URL": ""}, wantErr: "DATABASE_URL"},
		{name: "bad log level", env: map[string]string{"DATABASE_URL": dsn, "LOG_LEVEL": "loud"}, wantErr: "LogLevel"},
		{name: "bad log format", env: map[string]string{"DATABASE_URL": dsn, "LOG_FORMAT": "xml"}, wantErr: "LOG_FORMAT"},
		{name: "bad duration", env: map[string]string{"DATABASE_URL": dsn, "SHUTDOWN_TIMEOUT": "soon"}, wantErr: "ShutdownTimeout"},
		{name: "zero duration", env: map[string]string{"DATABASE_URL": dsn, "SHUTDOWN_TIMEOUT": "0s"}, wantErr: "SHUTDOWN_TIMEOUT"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := loadConfig(env.Options{Environment: tt.env})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}
