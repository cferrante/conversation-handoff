package config_test

import (
	"strings"
	"testing"

	"github.com/cferrante/conversation-handoff/internal/config"
)

// env returns a getenv that reads only the given values, so the tests never depend on the
// machine's environment.
func env(vals map[string]string) func(string) string {
	return func(k string) string { return vals[k] }
}

func TestDefaultsWhenNothingIsSet(t *testing.T) {
	for _, tc := range []struct {
		svc      config.Service
		wantPort int
	}{
		{config.API, 8091},
		{config.FakeProvider, 8092},
		{config.FakeModel, 8093},
		{config.Worker, 0},
	} {
		t.Run(tc.svc.Name, func(t *testing.T) {
			c, err := config.Load(tc.svc, nil, env(nil))
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if c.Port != tc.wantPort {
				t.Errorf("Port = %d, want %d", c.Port, tc.wantPort)
			}
			if c.DatabaseURL != config.DefaultDatabaseURL {
				t.Errorf("DatabaseURL = %q, want %q", c.DatabaseURL, config.DefaultDatabaseURL)
			}
		})
	}
}

func TestEnvironmentOverridesDefaults(t *testing.T) {
	c, err := config.Load(config.API, nil, env(map[string]string{
		"API_PORT":     "9100",
		"DATABASE_URL": "host=/tmp dbname=other",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Port != 9100 {
		t.Errorf("Port = %d, want 9100", c.Port)
	}
	if c.DatabaseURL != "host=/tmp dbname=other" {
		t.Errorf("DatabaseURL = %q, want the environment's value", c.DatabaseURL)
	}
}

func TestFlagsOverrideTheEnvironment(t *testing.T) {
	c, err := config.Load(config.FakeProvider,
		[]string{"-port", "9200", "-database-url", "dbname=from_flag"},
		env(map[string]string{"FAKE_PROVIDER_PORT": "9100", "DATABASE_URL": "dbname=from_env"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Port != 9200 || c.DatabaseURL != "dbname=from_flag" {
		t.Errorf("got port %d and database %q; want the flags' values", c.Port, c.DatabaseURL)
	}
}

func TestBadPortIsRefused(t *testing.T) {
	for _, v := range []string{"abc", "0", "70000", "-1"} {
		if _, err := config.Load(config.API, nil, env(map[string]string{"API_PORT": v})); err == nil {
			t.Errorf("API_PORT=%q was accepted; want an error", v)
		}
	}
}

func TestWorkerHasNoPortFlag(t *testing.T) {
	if _, err := config.Load(config.Worker, []string{"-port", "9000"}, env(nil)); err == nil {
		t.Fatal("the worker accepted -port; it listens on nothing")
	}
}

// The signing secret comes from the environment only: a flag would put it on a command line,
// where other users of the machine can read it.
func TestSecretComesFromTheEnvironmentOnly(t *testing.T) {
	c, err := config.Load(config.API, nil, env(map[string]string{"WEBHOOK_SECRET": "s3"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.WebhookSecret != "s3" {
		t.Errorf("WebhookSecret not read from WEBHOOK_SECRET")
	}
	for _, flag := range []string{"-webhook-secret", "-secret"} {
		_, err := config.Load(config.API, []string{flag, "x"}, env(nil))
		if err == nil || !strings.Contains(err.Error(), "not defined") {
			t.Errorf("%s was accepted (err %v); no flag may carry the secret", flag, err)
		}
	}
}

// The worker reaches the provider, and the sample reaches the API and the provider; their
// addresses default from the default ports and are settings like the rest.
func TestServiceAddressesDefaultFromThePortsAndCanBeSet(t *testing.T) {
	c, err := config.Load(config.Sample, nil, env(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.APIURL != "http://127.0.0.1:8091" || c.ProviderURL != "http://127.0.0.1:8092" {
		t.Errorf("defaults: API %q, provider %q", c.APIURL, c.ProviderURL)
	}
	c, err = config.Load(config.Worker, []string{"-provider-url", "http://127.0.0.1:9300"},
		env(map[string]string{"API_URL": "http://127.0.0.1:9200", "PROVIDER_URL": "http://127.0.0.1:9100"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.APIURL != "http://127.0.0.1:9200" || c.ProviderURL != "http://127.0.0.1:9300" {
		t.Errorf("overrides: API %q, provider %q; want the environment's API and the flag's provider", c.APIURL, c.ProviderURL)
	}
}
