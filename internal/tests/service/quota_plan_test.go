package service_test

import (
	"context"
	"testing"
	"time"

	"xtokenhub/internal/eventbus"
	"xtokenhub/internal/provider"
	"xtokenhub/internal/repository"
	"xtokenhub/internal/service"
	"xtokenhub/internal/tests/testutil"
)

// TestChannelQuotaPlan 档位只对 OpenCode Go 渠道生效，异常值回落 go。
func TestChannelQuotaPlan(t *testing.T) {
	db := testutil.NewMemoryDB(t)
	bus := eventbus.New()
	t.Cleanup(bus.Wait)
	svc := service.NewChannelService(repository.NewChannelRepository(db), provider.NewProber(2*time.Second), bus)
	ctx := context.Background()

	cases := []struct {
		name    string
		baseURL string
		plan    string
		want    string
	}{
		{"go-default", "https://opencode.ai/inference/go", "", "go"},
		{"go-plus", "https://opencode.ai/zen/go", "go-plus", "go-plus"},
		{"go-teams", "https://opencode.ai/inference/go/openai", "go-teams", "go-teams"},
		{"go-nonsense", "https://opencode.ai/inference/go", "enterprise", "go"},
		{"not-go", "https://api.deepseek.com", "go-plus", ""},
	}
	for _, tc := range cases {
		ch, err := svc.Create(ctx, &service.CreateInput{
			Name: tc.name, BaseURL: tc.baseURL, APIKey: "k", QuotaPlan: tc.plan,
		})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if ch.QuotaPlan != tc.want {
			t.Errorf("%s: quota_plan = %q, want %q", tc.name, ch.QuotaPlan, tc.want)
		}
	}
}
