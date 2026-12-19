// Package config reads each service's settings: a default, overridden by an environment
// variable, overridden by a flag. Nothing that listens or connects is hard-coded.
package config

import (
	"flag"
	"fmt"
	"io"
	"strconv"
)

// DefaultDatabaseURL connects over the local Unix socket as the operating-system user.
const DefaultDatabaseURL = "dbname=conversation_handoff"

// Service names a program and its listening port, if it has one.
type Service struct {
	Name        string
	PortEnv     string // empty when the service listens on nothing
	DefaultPort int
}

var (
	API          = Service{Name: "api", PortEnv: "API_PORT", DefaultPort: 8091}
	FakeProvider = Service{Name: "fakeprovider", PortEnv: "FAKE_PROVIDER_PORT", DefaultPort: 8092}
	Worker       = Service{Name: "worker"}
	Sample       = Service{Name: "sample"}
	Waiting      = Service{Name: "waiting"}
)

// Config is one service's settings.
type Config struct {
	Port          int
	DatabaseURL   string
	WebhookSecret string
	APIURL        string // where the API listens, for the programs that call it
	ProviderURL   string // where the SMS provider listens
}

// Load reads svc's settings from args (flags) and getenv. A flag beats its environment
// variable, which beats the default. The webhook secret has no flag: a command line is
// visible to every user of the machine, so the secret is read from WEBHOOK_SECRET only.
func Load(svc Service, args []string, getenv func(string) string) (Config, error) {
	c := Config{
		DatabaseURL:   DefaultDatabaseURL,
		WebhookSecret: getenv("WEBHOOK_SECRET"),
	}
	if v := getenv("DATABASE_URL"); v != "" {
		c.DatabaseURL = v
	}
	c.APIURL = orDefault(getenv("API_URL"), "http://127.0.0.1:"+strconv.Itoa(API.DefaultPort))
	c.ProviderURL = orDefault(getenv("PROVIDER_URL"), "http://127.0.0.1:"+strconv.Itoa(FakeProvider.DefaultPort))
	portText := ""
	if svc.PortEnv != "" {
		portText = strconv.Itoa(svc.DefaultPort)
		if v := getenv(svc.PortEnv); v != "" {
			portText = v
		}
	}

	fs := flag.NewFlagSet(svc.Name, flag.ContinueOnError)
	fs.SetOutput(io.Discard) // the caller prints the returned error
	fs.StringVar(&c.DatabaseURL, "database-url", c.DatabaseURL, "Postgres connection string (env DATABASE_URL)")
	fs.StringVar(&c.APIURL, "api-url", c.APIURL, "the API's address (env API_URL)")
	fs.StringVar(&c.ProviderURL, "provider-url", c.ProviderURL, "the SMS provider's address (env PROVIDER_URL)")
	if svc.PortEnv != "" {
		fs.StringVar(&portText, "port", portText, "port to listen on (env "+svc.PortEnv+")")
	}
	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("%s: %w", svc.Name, err)
	}

	if svc.PortEnv != "" {
		p, err := strconv.Atoi(portText)
		if err != nil || p < 1 || p > 65535 {
			return Config{}, fmt.Errorf("%s: port %q is not a number from 1 to 65535 (set by -port or %s)", svc.Name, portText, svc.PortEnv)
		}
		c.Port = p
	}
	return c, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
