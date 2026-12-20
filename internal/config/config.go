// Package config reads each service's settings: a default, overridden by an environment
// variable, overridden by a flag. Nothing that listens or connects is hard-coded.
package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// DefaultDatabaseURL connects over the local Unix socket as the operating-system user.
const DefaultDatabaseURL = "dbname=conversation_handoff"

// Service names a program and its listening port, if it has one.
type Service struct {
	Name        string
	PortEnv     string // empty when the service listens on nothing
	DefaultPort int
	AsksModel   bool // reads the model's settings
}

var (
	API          = Service{Name: "api", PortEnv: "API_PORT", DefaultPort: 8091}
	FakeProvider = Service{Name: "fakeprovider", PortEnv: "FAKE_PROVIDER_PORT", DefaultPort: 8092}
	FakeModel    = Service{Name: "fakemodel", PortEnv: "FAKE_MODEL_PORT", DefaultPort: 8093}
	Worker       = Service{Name: "worker", AsksModel: true}
	Eval         = Service{Name: "eval", AsksModel: true}
	ModelCheck   = Service{Name: "modelcheck", AsksModel: true}
	Sample       = Service{Name: "sample", AsksModel: true} // to name the model in its output
	Waiting      = Service{Name: "waiting"}
)

// Config is one service's settings.
type Config struct {
	Port          int
	DatabaseURL   string
	WebhookSecret string
	APIURL        string // where the API listens, for the programs that call it
	ProviderURL   string // where the SMS provider listens
	Model         Model
}

// Model is the model that answers customers. The zero value is none: the stub answers.
type Model struct {
	URL    string // an API of the OpenAI chat shape, up to but without /chat/completions
	Name   string
	APIKey string // empty if the API needs none; it must not be printed or logged
}

// IsSet says whether a model was chosen.
func (m Model) IsSet() bool { return m.URL != "" }

// Load reads svc's settings from args (flags) and getenv. A flag beats its environment
// variable, which beats the default. The webhook secret and the model's key have no flag: a
// command line is visible to every user of the machine, so they are read from WEBHOOK_SECRET
// and MODEL_API_KEY only.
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
	if svc.AsksModel {
		c.Model = Model{URL: getenv("MODEL_URL"), Name: getenv("MODEL_NAME"), APIKey: getenv("MODEL_API_KEY")}
		fs.StringVar(&c.Model.URL, "model-url", c.Model.URL, "the model API's address, such as http://127.0.0.1:11434/v1 (env MODEL_URL)")
		fs.StringVar(&c.Model.Name, "model-name", c.Model.Name, "the model's name (env MODEL_NAME)")
	}
	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("%s: %w", svc.Name, err)
	}
	if err := c.Model.check(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", svc.Name, err)
	}
	c.Model.URL = strings.TrimRight(c.Model.URL, "/")

	if svc.PortEnv != "" {
		p, err := strconv.Atoi(portText)
		if err != nil || p < 1 || p > 65535 {
			return Config{}, fmt.Errorf("%s: port %q is not a number from 1 to 65535 (set by -port or %s)", svc.Name, portText, svc.PortEnv)
		}
		c.Port = p
	}
	return c, nil
}

// check refuses half a choice, and an address that can't be used or that holds what may be a
// password or a key, since the address is shown. The errors don't repeat it for that reason.
func (m Model) check() error {
	switch {
	case m.URL == "" && m.Name == "":
		return nil
	case m.URL == "":
		return errors.New("MODEL_NAME is set but MODEL_URL is not set; set both to use a model, or neither for the stub")
	case m.Name == "":
		return errors.New("MODEL_URL is set but MODEL_NAME is not set; set both to use a model, or neither for the stub")
	}
	u, err := url.Parse(m.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("MODEL_URL is not an http or https address, such as http://127.0.0.1:11434/v1")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("MODEL_URL holds more than an address; a key goes in MODEL_API_KEY")
	}
	return nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
