package config_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/cferrante/conversation-handoff/internal/config"
)

const localModels = "http://127.0.0.1:11434/v1"

func TestTheModelsSettings(t *testing.T) {
	none, err := config.Load(config.Worker, nil, env(nil))
	if err != nil || none.Model.IsSet() || none.Model != (config.Model{}) {
		t.Errorf("with nothing set: %+v, %v; want no model", none.Model, err)
	}

	random := uuid.NewString()
	c, err := config.Load(config.Worker, nil, env(map[string]string{
		"MODEL_URL": localModels + "/", "MODEL_NAME": "llama3.1", "MODEL_API_KEY": random}))
	if err != nil || c.Model.URL != localModels || c.Model.Name != "llama3.1" || c.Model.APIKey != random || !c.Model.IsSet() {
		t.Errorf("from the environment: %+v, %v; want each value, the address without its last slash", c.Model, err)
	}

	c, err = config.Load(config.Worker, []string{"-model-url", "https://models.example/v1", "-model-name", "other"},
		env(map[string]string{"MODEL_URL": localModels, "MODEL_NAME": "llama3.1"}))
	if want := (config.Model{URL: "https://models.example/v1", Name: "other"}); err != nil || c.Model != want {
		t.Errorf("from flags: %+v, %v; want %+v", c.Model, err, want)
	}
}

// Criterion 6: half a choice isn't taken for none, which would let the stub answer for a model.
func TestOneModelSettingWithoutTheOtherIsRefused(t *testing.T) {
	for set, missing := range map[string]string{"MODEL_URL": "MODEL_NAME", "MODEL_NAME": "MODEL_URL"} {
		_, err := config.Load(config.Worker, nil, env(map[string]string{set: localModels}))
		if err == nil || !strings.Contains(err.Error(), missing+" is not set") {
			t.Errorf("%s alone: got %v; want an error that says %s is not set", set, err, missing)
		}
	}
}

// A program that asks no model isn't stopped by a model's settings.
func TestProgramsThatAskNoModelIgnoreItsSettings(t *testing.T) {
	for _, svc := range []config.Service{config.API, config.FakeProvider, config.FakeModel, config.Waiting} {
		c, err := config.Load(svc, nil, env(map[string]string{"MODEL_NAME": "llama3.1"}))
		if err != nil || c.Model != (config.Model{}) {
			t.Errorf("%s: %+v, %v; want no model and no error", svc.Name, c.Model, err)
		}
	}
}

// The address may be shown and logged, so it can't hold a password or a key. The error doesn't
// repeat it.
func TestAModelAddressThatCantBeUsedIsRefused(t *testing.T) {
	random := uuid.NewString()
	for what, address := range map[string]string{
		"no scheme":           "127.0.0.1:11434/v1",
		"another scheme":      "ftp://models.example/v1",
		"no host":             "http://",
		"a password":          "http://me:" + random + "@models.example/v1",
		"a key in the query":  "http://models.example/v1?key=" + random,
		"a port not a number": "http://models.example:" + random + "/v1",
	} {
		_, err := config.Load(config.Worker, nil, env(map[string]string{"MODEL_URL": address, "MODEL_NAME": "llama3.1"}))
		if err == nil || !strings.Contains(err.Error(), "MODEL_URL") {
			t.Errorf("%s: got %v; want an error that names MODEL_URL", what, err)
		} else if strings.Contains(err.Error(), random) {
			t.Errorf("%s: the error repeats it: %v", what, err)
		}
	}
}

// Criterion 7, the settings' part: a flag would put the key on a command line.
func TestTheModelsKeyHasNoFlag(t *testing.T) {
	for _, flag := range []string{"-model-api-key", "-api-key", "-model-key"} {
		_, err := config.Load(config.Worker, []string{flag, "x"}, env(nil))
		if err == nil || !strings.Contains(err.Error(), "not defined") {
			t.Errorf("%s was accepted (err %v); no flag may carry the key", flag, err)
		}
	}
}
