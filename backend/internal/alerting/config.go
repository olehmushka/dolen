package alerting

import (
	"errors"
	"fmt"
	"time"

	"github.com/caarlos0/env/v11"

	"github.com/olehmushka/dolen/backend/internal/alerting/app"
)

type envConfig struct {
	InternetDownAfter time.Duration `env:"ALERT_INTERNET_DOWN_AFTER" envDefault:"2m"`
	EvalInterval      time.Duration `env:"ALERT_EVAL_INTERVAL" envDefault:"15s"`
}

// LoadConfig reads the alert rule settings from the environment.
func LoadConfig() (app.Config, error) {
	return loadConfig(env.Options{})
}

func loadConfig(opts env.Options) (app.Config, error) {
	c, err := env.ParseAsWithOptions[envConfig](opts)
	if err != nil {
		return app.Config{}, fmt.Errorf("load alerting config: %w", err)
	}
	var errs []error
	if c.InternetDownAfter <= 0 {
		errs = append(errs, fmt.Errorf("ALERT_INTERNET_DOWN_AFTER must be positive, got %s", c.InternetDownAfter))
	}
	if c.EvalInterval <= 0 {
		errs = append(errs, fmt.Errorf("ALERT_EVAL_INTERVAL must be positive, got %s", c.EvalInterval))
	}
	if err := errors.Join(errs...); err != nil {
		return app.Config{}, fmt.Errorf("load alerting config: %w", err)
	}
	return app.Config{InternetDownAfter: c.InternetDownAfter, EvalInterval: c.EvalInterval}, nil
}
