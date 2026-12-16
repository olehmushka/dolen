package alerting

import (
	"testing"
	"time"

	"github.com/caarlos0/env/v11"
)

func TestLoadConfig(t *testing.T) {
	cfg, err := loadConfig(env.Options{Environment: map[string]string{}})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InternetDownAfter != 2*time.Minute || cfg.EvalInterval != 15*time.Second {
		t.Fatalf("defaults = %+v", cfg)
	}
	cfg, err = loadConfig(env.Options{Environment: map[string]string{
		"ALERT_INTERNET_DOWN_AFTER": "5m", "ALERT_EVAL_INTERVAL": "1s",
	}})
	if err != nil || cfg.InternetDownAfter != 5*time.Minute || cfg.EvalInterval != time.Second {
		t.Fatalf("cfg = %+v, err = %v", cfg, err)
	}
	for _, bad := range []map[string]string{
		{"ALERT_INTERNET_DOWN_AFTER": "0s"},
		{"ALERT_EVAL_INTERVAL": "-1s"},
		{"ALERT_INTERNET_DOWN_AFTER": "soon"},
	} {
		if _, err := loadConfig(env.Options{Environment: bad}); err == nil {
			t.Fatalf("%v: want error", bad)
		}
	}
}
