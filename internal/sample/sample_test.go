package sample

import (
	"testing"

	"github.com/cferrante/conversation-handoff/internal/app"
	"github.com/cferrante/conversation-handoff/internal/facts"
)

// A slow first answer isn't taken for a worker that isn't running.
func TestTheSampleWaitsLongerThanOneModelCall(t *testing.T) {
	if with, without := (&Run{Model: "m"}).patience(), (&Run{}).patience(); with <= app.ModelLimit || without >= app.ModelLimit {
		t.Errorf("it waits %v for a model and %v for the stub; want more than %v only for a model", with, without, app.ModelLimit)
	}
}

// Over the limit, every question to the sample brand would fail.
func TestTheSampleBrandsFactsFitTheLimit(t *testing.T) {
	total := 0
	for _, f := range brandFacts {
		total += len(f.Name) + len(f.Body)
	}
	if total == 0 || total > facts.MaxTotal {
		t.Errorf("the sample brand has %d characters of facts; want some, at most %d", total, facts.MaxTotal)
	}
}
