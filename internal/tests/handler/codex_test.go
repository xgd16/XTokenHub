package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"xtokenhub/internal/handler/admin"
	"xtokenhub/internal/model"
	"xtokenhub/internal/provider"
	"xtokenhub/internal/repository"
	"xtokenhub/internal/service"
	"xtokenhub/internal/tests/testutil"
)

type codexHandlerSearchStub struct{}

func (codexHandlerSearchStub) Search(context.Context, string, string, int) ([]provider.AnySearchResult, error) {
	return nil, nil
}
func (codexHandlerSearchStub) Extract(context.Context, string, string) (*provider.AnySearchExtract, error) {
	return nil, nil
}
func (codexHandlerSearchStub) Test(context.Context, string) error { return nil }

type codexHandlerCompleterStub struct{}

func (codexHandlerCompleterStub) Complete(context.Context, string, string, string) (string, error) {
	return `{}`, nil
}

type codexHandlerOfficialStub struct{}

func (codexHandlerOfficialStub) ModelMetadata(
	context.Context, model.Channel, string,
) (*provider.OfficialModelMetadata, error) {
	return nil, nil
}

func (codexHandlerOfficialStub) FetchDocument(
	context.Context, string,
) (*provider.AnySearchExtract, error) {
	return nil, nil
}

// TestCodexEnrollReleasesOnlySelectedKey 固定注册接口的两个安全契约：
// 响应禁止缓存，并且只释放 Web 选择的那一个 Key。
func TestCodexEnrollReleasesOnlySelectedKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	db := testutil.NewMemoryDB(t)
	chRepo := repository.NewChannelRepository(db)
	keyRepo := repository.NewAPIKeyRepository(db)
	customRepo := repository.NewCustomModelRepository(db)
	codexRepo := repository.NewCodexRepository(db)
	if err := chRepo.Create(ctx, &model.Channel{
		Name: "acme", Provider: model.ProviderOpenAICompatible, BaseURL: "https://upstream",
		APIKey: "upstream-secret", Models: "acme-one", Status: model.ChannelEnabled,
	}); err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	selected := &model.APIKey{Name: "selected", Key: "sk-xt-selected", Status: model.KeyEnabled}
	other := &model.APIKey{Name: "other", Key: "sk-xt-other-must-not-leak", Status: model.KeyEnabled}
	if err := keyRepo.Create(ctx, selected); err != nil {
		t.Fatalf("seed selected key: %v", err)
	}
	if err := keyRepo.Create(ctx, other); err != nil {
		t.Fatalf("seed other key: %v", err)
	}
	svc := service.NewCodexService(codexRepo, keyRepo, chRepo, customRepo,
		codexHandlerCompleterStub{}, codexHandlerSearchStub{}, codexHandlerOfficialStub{})
	if err := svc.EnsureDefaults(ctx); err != nil {
		t.Fatalf("ensure defaults: %v", err)
	}
	if _, err := svc.UpdateDefault(ctx, selected.ID, "acme-one"); err != nil {
		t.Fatalf("update default: %v", err)
	}

	body := bytes.NewBufferString(`{"base_url":"http://127.0.0.1:9192","supported_plan_versions":[1],"installation_id":"i"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/codex/enroll", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = req
	admin.NewCodexHandler(svc).Enroll(c)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Fatalf("Cache-Control = %q", got)
	}
	var response struct {
		Code int `json:"code"`
		Data struct {
			Credential struct {
				Key string `json:"key"`
			} `json:"credential"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Data.Credential.Key != selected.Key {
		t.Fatalf("selected key not returned")
	}
	if strings.Contains(rec.Body.String(), other.Key) {
		t.Fatal("未选中的 Key 被注册响应泄漏")
	}
}
