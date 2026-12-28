package main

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

	"github.com/yetone/magpie/internal/gui"
)

// Reuse Magpie's in-process handlers for the analyses that are built from
// session files and routing history. No socket or browser is involved.
var usageHandler = sync.OnceValue(func() http.Handler { return gui.Handler(nil, nil) })

const hiddenRequestIssue = "已关闭请求正文显示"

func usageAPI(ctx context.Context, path string, query url.Values, input, output any) error {
	w, err := usageResponse(ctx, path, query, input, "")
	if err != nil || output == nil {
		return err
	}
	return json.Unmarshal(w.Body.Bytes(), output)
}

// The two large session endpoints accept a tag from the last response.
// The listing can also send runs of unchanged rows with X-Magpie-Delta.
func usageResponse(ctx context.Context, path string, query url.Values, input any, had string) (*httptest.ResponseRecorder, error) {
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
	usageHandler().ServeHTTP(w, req)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if w.Code < 200 || w.Code >= 300 {
		var gone struct{ Archive string }
		if w.Code == http.StatusNotFound && json.Unmarshal(w.Body.Bytes(), &gone) == nil && gone.Archive != "" {
			switch gone.Archive {
			case "hidden":
				return nil, errors.New(hiddenRequestIssue)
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
		return nil, fmt.Errorf("Magpie (%d) %s", w.Code, strings.TrimSpace(w.Body.String()))
	}
	return w, nil
}
