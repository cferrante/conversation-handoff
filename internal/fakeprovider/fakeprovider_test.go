package fakeprovider_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/cferrante/conversation-handoff/internal/fakeprovider"
	"github.com/cferrante/conversation-handoff/internal/provider"
)

func TestSendsAreRecordedAndARepeatedKeyIsDropped(t *testing.T) {
	fake := fakeprovider.New()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	client := &provider.HTTPClient{BaseURL: srv.URL}
	ctx := context.Background()

	first := provider.Message{Key: "k1", From: "+15550199", To: "+15550100", Body: "hello"}
	for i := 0; i < 2; i++ {
		if err := client.Send(ctx, first); err != nil {
			t.Fatalf("send %d: %v", i+1, err)
		}
	}
	second := provider.Message{Key: "k2", From: "+15550199", To: "+15550100", Body: "again"}
	if err := client.Send(ctx, second); err != nil {
		t.Fatalf("send k2: %v", err)
	}

	got := fake.Sent()
	if len(got) != 2 || got[0] != first || got[1] != second {
		t.Fatalf("sent = %+v; want k1 then k2, once each", got)
	}
}

func TestASendWithoutAKeyIsRefused(t *testing.T) {
	srv := httptest.NewServer(fakeprovider.New())
	defer srv.Close()
	client := &provider.HTTPClient{BaseURL: srv.URL}
	if err := client.Send(context.Background(), provider.Message{From: "a", To: "b", Body: "c"}); err == nil {
		t.Fatal("a send with no idempotency key was accepted")
	}
}
