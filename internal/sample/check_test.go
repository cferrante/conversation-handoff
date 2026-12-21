package sample_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/config"
	"github.com/cferrante/conversation-handoff/internal/fakemodel"
	"github.com/cferrante/conversation-handoff/internal/sample"
)

// Criterion 3: a chosen model that can't be used is found before anything starts, and the error
// says what to do. One that answers or hands off is ready.
// A model's first answer may include loading it, and gets longer; the second is timed as a
// customer's question is.
func TestTheModelMayLoadThenMustAnswerInTime(t *testing.T) {
	limits := sample.Limits{Load: time.Second, Answer: 200 * time.Millisecond}
	quick, slow := fakemodel.Answer("We open at 9.", "hours"), 500*time.Millisecond
	for name, tc := range map[string]struct {
		first, second time.Duration // how long each answer takes
		want          string        // in the error; empty if the model is ready
		calls         int
	}{
		"it loads, then answers in time": {slow, 0, "", 2},
		"it takes too long to load":      {3 * time.Second, 0, "didn't load", 1},
		"loaded, it is still too slow":   {slow, slow, "once loaded", 2},
	} {
		model := &fakemodel.Server{Respond: func(call int, _ fakemodel.Asked) fakemodel.Response {
			if call == 1 {
				return fakemodel.Response{Text: quick, After: tc.first}
			}
			return fakemodel.Response{Text: quick, After: tc.second}
		}}
		srv := httptest.NewServer(model)
		err := sample.CheckModelWithin(context.Background(), config.Model{URL: srv.URL, Name: "a-model"}, limits)
		srv.Close()
		if (err == nil) != (tc.want == "") || (err != nil && !strings.Contains(err.Error(), tc.want)) || len(model.Asked()) != tc.calls {
			t.Errorf("%s: %v after %d calls; want %q after %d", name, err, len(model.Asked()), tc.want, tc.calls)
		}
	}
	if sample.DefaultLimits.Load < 5*time.Minute || sample.DefaultLimits.Answer != app.ModelLimit {
		t.Errorf("limits %+v; want 5 minutes to load, then the customer's limit, %v", sample.DefaultLimits, app.ModelLimit)
	}
}

func TestTheChosenModelIsChecked(t *testing.T) {
	answers := fakemodel.Response{Text: fakemodel.Answer("We open at 9.", "hours")}
	for name, tc := range map[string]struct {
		resp fakemodel.Response
		want []string // in the error; empty if the model is ready
	}{
		"it answers":       {answers, nil},
		"it hands off":     {fakemodel.Response{Text: fakemodel.Handoff("")}, nil},
		"it isn't there":   {fakemodel.Response{Status: http.StatusNotFound, Text: "model 'a-model' not found"}, []string{"a-model isn't", "ollama pull a-model", "/v1"}},
		"a key is needed":  {fakemodel.Response{Status: http.StatusUnauthorized, Text: "who are you?"}, []string{"401", "MODEL_API_KEY"}},
		"the key is wrong": {fakemodel.Response{Status: http.StatusForbidden, Text: "not you"}, []string{"403", "MODEL_API_KEY"}},
		"it is broken":     {fakemodel.Response{Status: http.StatusInternalServerError, Text: "out of memory"}, []string{"500"}},
		"not the format":   {fakemodel.Response{Text: "We open at 9."}, []string{"format", "another model"}},
	} {
		srv := httptest.NewServer(fakemodel.Always(tc.resp))
		m := config.Model{URL: srv.URL + "/v1", Name: "a-model", APIKey: uuid.NewString()}
		err := sample.CheckModel(context.Background(), m)
		srv.Close()
		if len(tc.want) == 0 {
			if err != nil {
				t.Errorf("%s: %v; want it ready", name, err)
			}
			continue
		}
		for _, want := range tc.want {
			if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), m.APIKey) {
				t.Errorf("%s: error %v; want one that says %q", name, err, want)
			}
		}
	}

	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	err := sample.CheckModel(context.Background(), config.Model{URL: gone.URL, Name: "a-model"})
	if err == nil || !strings.Contains(err.Error(), "nothing answers at "+gone.URL) || !strings.Contains(err.Error(), "ollama serve") {
		t.Errorf("nothing there: %v; want an error that says so, with the fix", err)
	}
	if err := sample.CheckModel(context.Background(), config.Model{}); err != nil {
		t.Errorf("no model chosen: %v; want nothing to check", err)
	}
}
