package daemon

import (
	"cmp"
	"context"
	"strings"

	"connectrpc.com/connect/v2"

	pairv1 "github.com/FooFishes/pairwise/gen/pair/v1"
)

func (h *hub) settings() *pairv1.Settings {
	cfg := h.access.config()
	return &pairv1.Settings{Host: cfg.Host, Auth: cfg.Auth, Authenticated: cfg.Authenticated(), Urls: h.access.urls()}
}

func (h *hub) GetSettings(context.Context, *pairv1.GetSettingsRequest) (*pairv1.GetSettingsResponse, error) {
	return &pairv1.GetSettingsResponse{Settings: h.settings()}, nil
}

// UpdateSettings 应用并保存工作台的访问设置. 发起修改的浏览器不因此失去访问:
// 原地址仍可达而认证由关变开时随响应签发会话 Cookie; 原地址不再可达时返回新地址.
func (h *hub) UpdateSettings(ctx context.Context, req *pairv1.UpdateSettingsRequest) (*pairv1.UpdateSettingsResponse, error) {
	before := h.access.config()
	cfg := Config{Host: cmp.Or(strings.TrimSpace(req.Host), defaultHost), Auth: req.Auth}
	if err := h.access.update(cfg); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err.Error())
	}
	if cfg.Host != before.Host {
		h.mu.Lock()
		for _, p := range h.projects {
			if p.svc != nil {
				p.svc.SetUIURL(h.access.base() + "/#/p/" + p.id)
			}
		}
		h.mu.Unlock()
	}
	res := &pairv1.UpdateSettingsResponse{Settings: h.settings()}
	host, ok := ctx.Value(callerHostKey{}).(string)
	switch {
	case !ok:
	case cfg.Host != before.Host && !h.access.reachable(host, cfg):
		res.Redirect, _ = h.access.loginURL()
	case cfg.Authenticated() && !before.Authenticated():
		if info, ok := connect.CallInfoForServerContext(ctx); ok {
			info.ResponseHeader().Add("Set-Cookie", h.access.auth.session().String())
		}
	}
	return res, nil
}

// IssueLogin 签发一次性登录令牌. 未开启认证时工作台地址可直接打开, 不需要令牌.
func (h *hub) IssueLogin(context.Context, *pairv1.IssueLoginRequest) (*pairv1.IssueLoginResponse, error) {
	if !h.access.config().Authenticated() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, "未开启认证，工作台地址无需令牌即可打开")
	}
	return &pairv1.IssueLoginResponse{Token: h.access.auth.issue()}, nil
}
