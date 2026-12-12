// Package ai is a thin OpenAI-compatible client. It never stores anything;
// the endpoint and key come from the encrypted store.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	BaseURL     string
	Key         string
	Model       string
	Temperature float64
	HTTP        *http.Client
}

func New(baseURL, key, model string, temp float64) *Client {
	return &Client{
		BaseURL:     strings.TrimRight(baseURL, "/"),
		Key:         key,
		Model:       model,
		Temperature: temp,
		HTTP: &http.Client{
			// No overall timeout: streams can legitimately run for minutes.
			Transport: &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				MaxIdleConnsPerHost: 4,
				IdleConnTimeout:     90 * time.Second,
			},
		},
	}
}

type payload struct {
	Messages   json.RawMessage `json:"messages"`
	Tools      json.RawMessage `json:"tools,omitempty"`
	ToolChoice json.RawMessage `json:"toolChoice,omitempty"`
	Stream     bool            `json:"stream"`
	MaxTokens  int             `json:"maxTokens,omitempty"`
}

// Chat forwards a chat completion request and returns the raw upstream
// response. The caller streams it through.
func (c *Client) Chat(ctx context.Context, raw []byte) (*http.Response, error) {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("请求格式有误：%w", err)
	}
	if len(p.Messages) == 0 {
		return nil, fmt.Errorf("缺少对话内容")
	}
	body := map[string]any{
		"model":       c.Model,
		"messages":    p.Messages,
		"temperature": c.Temperature,
		"stream":      true,
	}
	if len(p.Tools) > 0 && string(p.Tools) != "null" {
		body["tools"] = p.Tools
		if len(p.ToolChoice) > 0 && string(p.ToolChoice) != "null" {
			body["tool_choice"] = p.ToolChoice
		}
	}
	if p.MaxTokens > 0 {
		body["max_tokens"] = p.MaxTokens
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(buf))
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("连接 AI 服务失败：%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		defer cancel()
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(msg, &e)
		if e.Error.Message != "" {
			return nil, fmt.Errorf("AI 服务返回 %d：%s", resp.StatusCode, e.Error.Message)
		}
		return nil, fmt.Errorf("AI 服务返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	// The caller streams and closes the body; cancel rides along with it.
	resp.Body = &cancelOnClose{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelOnClose struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelOnClose) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}
