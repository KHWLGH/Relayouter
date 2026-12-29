package magpieapi

import (
	"context"
	"errors"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// ProviderKey always names a particular upstream key. An empty account
// would make Magpie return the provider's first key instead.
func (c Client) ProviderKey(ctx context.Context, id, ref string) (string, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(ref) == "" {
		return "", errors.New("请选择供应商和密钥")
	}
	var reply struct{ Key string }
	input := map[string]string{"id": id, "account": ref}
	if err := c.Call(ctx, "provider/key", nil, input, &reply); err != nil {
		// An error body can contain echoed credentials.
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("无法读取这把密钥，请刷新后重试")
	}
	if reply.Key == "" || provider.KeyID(reply.Key) != ref {
		return "", errors.New("密钥已变更，请刷新后重试")
	}
	return reply.Key, nil
}

// AllProviderKeys is reserved for copying an explicitly selected full
// list. Reject added, removed or reordered rows before clipboard access.
func (c Client) AllProviderKeys(ctx context.Context, id string, keys []provider.KeyInfo) (string, error) {
	if strings.TrimSpace(id) == "" || len(keys) < 2 {
		return "", errors.New("请选择要复制的密钥")
	}
	var reply struct {
		Key   string
		Count int
	}
	if err := c.Call(ctx, "provider/key", nil, map[string]any{"id": id, "allKeys": true}, &reply); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("无法读取密钥列表，请刷新后重试")
	}
	values := strings.Split(reply.Key, "\n")
	if reply.Count != len(keys) || len(values) != len(keys) {
		return "", errors.New("密钥数量已变更，请刷新后重试")
	}
	for i, value := range values {
		if value == "" || provider.KeyID(value) != keys[i].ID || provider.Mask(value) != keys[i].Masked {
			return "", errors.New("密钥列表已变更，请刷新后重试")
		}
	}
	return reply.Key, nil
}

// TestProviderKeys pins a single test (including a disabled key), or
// asks Magpie for every enabled key. Never associate answers by position.
func (c Client) TestProviderKeys(ctx context.Context, id, model string, refs []string) (map[string]provider.Result, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(model) == "" || len(refs) == 0 {
		return nil, errors.New("请选择供应商、模型和密钥")
	}
	want := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if strings.TrimSpace(ref) == "" || want[ref] {
			return nil, errors.New("密钥列表无效，请刷新后重试")
		}
		want[ref] = true
	}
	input := map[string]any{"id": id, "test": []string{model}}
	if len(refs) == 1 {
		input["account"] = refs[0]
	} else {
		input["every"] = true
	}
	var reply struct {
		Keys    []provider.KeyTest
		Results []provider.Result
	}
	if err := c.Call(ctx, "provider/test", nil, input, &reply); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("Magpie 未能完成密钥测试")
	}
	if len(refs) == 1 && len(reply.Keys) == 0 {
		reply.Keys = []provider.KeyTest{{ID: refs[0], Results: reply.Results}}
	}
	results := make(map[string]provider.Result, len(refs))
	for _, key := range reply.Keys {
		if !want[key.ID] || len(key.Results) != 1 || key.Results[0].Model != model {
			return nil, errors.New("测试结果与所选密钥或模型不一致，请刷新后重试")
		}
		delete(want, key.ID)
		results[key.ID] = key.Results[0]
	}
	if len(want) > 0 {
		return nil, errors.New("部分密钥未返回测试结果，请刷新后重试")
	}
	return results, nil
}
