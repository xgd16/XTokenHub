package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"xtokenhub/internal/pkg/errs"
	"xtokenhub/internal/pkg/resp"
	"xtokenhub/internal/service"
)

// CodexHandler 暴露 Codex 默认设置、AnySearch、模型研究、审核和注册计划。
type CodexHandler struct {
	svc *service.CodexService
}

func NewCodexHandler(svc *service.CodexService) *CodexHandler {
	return &CodexHandler{svc: svc}
}

// Settings GET /api/v1/codex/settings
func (h *CodexHandler) Settings(c *gin.Context) {
	out, err := h.svc.Settings(c.Request.Context())
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// UpdateDefault PUT /api/v1/codex/settings
func (h *CodexHandler) UpdateDefault(c *gin.Context) {
	var in struct {
		DefaultKeyID int64  `json:"default_key_id"`
		DefaultModel string `json:"default_model"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, errs.New(errs.CodeInvalidParams, "参数错误"))
		return
	}
	out, err := h.svc.UpdateDefault(c.Request.Context(), in.DefaultKeyID, in.DefaultModel)
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// UpdateAnySearch PUT /api/v1/codex/anysearch
func (h *CodexHandler) UpdateAnySearch(c *gin.Context) {
	var in struct {
		Key string `json:"key"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, errs.New(errs.CodeInvalidParams, "参数错误"))
		return
	}
	if err := h.svc.UpdateAnySearchKey(c.Request.Context(), in.Key); err != nil {
		resp.Fail(c, err)
		return
	}
	out, err := h.svc.Settings(c.Request.Context())
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// TestAnySearch POST /api/v1/codex/anysearch/test
func (h *CodexHandler) TestAnySearch(c *gin.Context) {
	if err := h.svc.TestAnySearch(c.Request.Context()); err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, map[string]bool{"ok": true})
}

// ResearchModel POST /api/v1/codex/profiles/research
func (h *CodexHandler) ResearchModel(c *gin.Context) {
	var in service.CodexResearchInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, errs.New(errs.CodeInvalidParams, "参数错误"))
		return
	}
	out, err := h.svc.StartModelResearch(c.Request.Context(), in)
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// ResearchPublic POST /api/v1/codex/research/public
func (h *CodexHandler) ResearchPublic(c *gin.Context) {
	var in service.CodexResearchInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, errs.New(errs.CodeInvalidParams, "参数错误"))
		return
	}
	out, err := h.svc.StartPublicResearch(c.Request.Context(), in)
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// Job GET /api/v1/codex/research/:id
func (h *CodexHandler) Job(c *gin.Context) {
	out, err := h.svc.Job(c.Request.Context(), c.Param("id"))
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// CancelJob POST /api/v1/codex/research/:id/cancel
func (h *CodexHandler) CancelJob(c *gin.Context) {
	out, err := h.svc.CancelJob(c.Request.Context(), c.Param("id"))
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// Jobs GET /api/v1/codex/research
func (h *CodexHandler) Jobs(c *gin.Context) {
	out, err := h.svc.Jobs(c.Request.Context(), 50)
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// Profiles GET /api/v1/codex/profiles
func (h *CodexHandler) Profiles(c *gin.Context) {
	out, err := h.svc.Profiles(c.Request.Context())
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// Review POST /api/v1/codex/profiles/:id/review
func (h *CodexHandler) Review(c *gin.Context) {
	id64, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id64 == 0 {
		resp.Fail(c, errs.New(errs.CodeInvalidParams, "非法档案 ID"))
		return
	}
	var in struct {
		Proposal service.CodexProfileProposal `json:"proposal"`
		Approve  bool                         `json:"approve"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, errs.New(errs.CodeInvalidParams, "参数错误"))
		return
	}
	out, err := h.svc.ReviewProfile(c.Request.Context(), uint(id64), in.Proposal, in.Approve)
	if err != nil {
		resp.Fail(c, err)
		return
	}
	resp.OK(c, out)
}

// Enroll POST /api/v1/codex/enroll —— 只给菜单栏返回 Web 选中的那个 Key。
func (h *CodexHandler) Enroll(c *gin.Context) {
	var in service.CodexEnrollInput
	if err := c.ShouldBindJSON(&in); err != nil {
		resp.Fail(c, errs.New(errs.CodeInvalidParams, "参数错误"))
		return
	}
	out, err := h.svc.Enroll(c.Request.Context(), in)
	if err != nil {
		resp.Fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store, max-age=0")
	c.Header("Pragma", "no-cache")
	resp.OK(c, out)
}
