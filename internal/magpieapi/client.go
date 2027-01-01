// Package magpieapi connects the desktop client to Magpie's Go APIs and
// in-process management handler.
package magpieapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/gui"
	"github.com/yetone/magpie/internal/provider"
)

// Local uses native operations and the shared in-process handler.
var Local Client

var localHandler = sync.OnceValue(func() http.Handler { return gui.Handler(nil, nil) })

const HiddenRequestIssue = "已关闭请求正文显示"

// The zero value runs locally. A supplied handler takes precedence over
// native operations so tests can avoid changing real account state.
type Client struct {
	Handler http.Handler
}

type Response struct {
	Body  []byte
	Tag   string
	Delta string
	Same  bool
}

func (c Client) DeleteSessions(ctx context.Context, agent string, ids []string) (gui.DeletedSessions, error) {
	var result gui.DeletedSessions
	err := c.Call(ctx, "sessions/delete", nil, map[string]any{"agent": agent, "ids": ids}, &result)
	return result, err
}

func (c Client) ResetQuota(ctx context.Context, vendor, user, credit string) (provider.ResetOutcome, error) {
	var result provider.ResetOutcome
	input := map[string]string{"provider": vendor, "user": user, "credit": credit}
	err := c.Call(ctx, "usage/codex-reset", nil, input, &result)
	return result, err
}

// ModelJob runs only against the gateway owned by this desktop. Never pass
// private descriptions to an external process just because it holds the port.
func (c Client) ModelJob(ctx context.Context, gw *gateway.Server, path string, input, output any) error {
	if path != "library/market/translate" && path != "groups/draft" || input == nil {
		return errors.New("未知的模型任务")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.Handler == nil {
		if gw == nil || gw.Addr() == "" {
			return errors.New("请先启动内置网关")
		}
		c.Handler = gui.Handler(nil, gw)
	}
	return c.Call(ctx, path, nil, input, output)
}

// Call reads JSON with GET, or posts a non-nil input as JSON.
func (c Client) Call(ctx context.Context, path string, query url.Values, input, output any) error {
	response, err := c.request(ctx, path, query, input, "")
	if err != nil || output == nil {
		return err
	}
	return json.Unmarshal(response.Body, output)
}

// Get returns the raw body and optional incremental session metadata.
func (c Client) Get(ctx context.Context, path string, query url.Values, previousTag string) (*Response, error) {
	return c.request(ctx, path, query, nil, previousTag)
}

func (c Client) request(ctx context.Context, path string, query url.Values, input any, had string) (*Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	method := http.MethodGet
	var data []byte
	if input != nil {
		var err error
		method = http.MethodPost
		data, err = json.Marshal(input)
		if err != nil {
			return nil, err
		}
		if c.Handler == nil {
			if handled, err := managementPost(ctx, path, data); handled {
				if err != nil {
					return nil, err
				}
				return &Response{Body: []byte(`{"ok":true}`)}, nil
			}
		}
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, "/api/"+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if had != "" {
		req.Header.Set("X-Magpie-Had", had)
	}
	w := httptest.NewRecorder()
	handler := c.Handler
	if handler == nil {
		handler = localHandler()
	}
	handler.ServeHTTP(w, req)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if w.Code < 200 || w.Code >= 300 {
		var gone struct{ Archive string }
		if w.Code == http.StatusNotFound && json.Unmarshal(w.Body.Bytes(), &gone) == nil && gone.Archive != "" {
			switch gone.Archive {
			case "hidden":
				return nil, errors.New(HiddenRequestIssue)
			case "off":
				return nil, errors.New("这次请求未保留正文或归档")
			case "cut":
				return nil, errors.New("这次请求的归档不完整")
			case "unread":
				return nil, errors.New("无法解析已保存的请求内容")
			default:
				return nil, errors.New("找不到这次请求的归档正文")
			}
		}
		if w.Code == http.StatusForbidden {
			return nil, errors.New("当前身份无权读取此内容")
		}
		return nil, fmt.Errorf("本机接口 (%d) %s", w.Code, strings.TrimSpace(w.Body.String()))
	}
	return &Response{
		Body:  w.Body.Bytes(),
		Tag:   w.Header().Get("X-Magpie-Tag"),
		Delta: w.Header().Get("X-Magpie-Delta"),
		Same:  had != "" && w.Header().Get("X-Magpie-Same") == "1",
	}, nil
}
