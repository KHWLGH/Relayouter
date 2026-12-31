package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	gatewayChatPath  = "/v1/chat/completions"
	gatewayBodyLimit = 1 << 20
)

// Windows time.Now can round an entire loopback request down to zero.
var (
	gatewayKernel  = syscall.NewLazyDLL("kernel32.dll")
	gatewayCounter = gatewayKernel.NewProc("QueryPerformanceCounter")
	gatewayHz      = readCounter(gatewayKernel.NewProc("QueryPerformanceFrequency"))
)

func readCounter(proc *syscall.LazyProc) int64 {
	var value int64
	proc.Call(uintptr(unsafe.Pointer(&value)))
	return value
}

type gatewayResult struct {
	Concurrency int
	Stream      bool
	PerSecond   float64
	LatencyUS   []int64
	FirstByteUS []int64
}

type chatMessage struct {
	Role    string `json:"role,omitempty"`
	Content string `json:"content,omitempty"`
}

type chatChoice struct {
	Index        int          `json:"index"`
	Message      *chatMessage `json:"message,omitempty"`
	Delta        *chatMessage `json:"delta,omitempty"`
	FinishReason *string      `json:"finish_reason"`
}

type chatReply struct {
	ID      string          `json:"id"`
	Object  string          `json:"object"`
	Created int64           `json:"created"`
	Model   string          `json:"model"`
	Choices []chatChoice    `json:"choices"`
	Usage   json.RawMessage `json:"usage,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

func newProvider() *httptest.Server {
	usage := json.RawMessage(`{"prompt_tokens":7,"prompt_tokens_details":{"cached_tokens":3},"completion_tokens":2,"total_tokens":9}`)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != gatewayChatPath {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sample-key" {
			http.Error(w, "expected mock provider credential", http.StatusUnauthorized)
			return
		}
		var in struct {
			Model    string
			Stream   bool
			Messages []chatMessage
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, gatewayBodyLimit))
		if err != nil || json.Unmarshal(body, &in) != nil || in.Model != "demo" {
			http.Error(w, "expected a JSON request for model demo", http.StatusBadRequest)
			return
		}
		if len(in.Messages) == 0 || in.Messages[len(in.Messages)-1].Role != "user" {
			http.Error(w, "expected a user message", http.StatusBadRequest)
			return
		}
		answer := "relay-ok-" + in.Messages[len(in.Messages)-1].Content
		reply := chatReply{
			ID:      fmt.Sprintf("chatcmpl-%d", readCounter(gatewayCounter)),
			Created: time.Now().Unix(),
			Model:   "demo",
		}
		stop := "stop"
		w.Header().Set("Cache-Control", "no-cache")
		enc := json.NewEncoder(w)
		if !in.Stream {
			w.Header().Set("Content-Type", "application/json")
			reply.Object = "chat.completion"
			message := &chatMessage{Role: "assistant", Content: answer}
			reply.Choices = []chatChoice{{Message: message, FinishReason: &stop}}
			reply.Usage = usage
			enc.Encode(reply)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream")
		reply.Object = "chat.completion.chunk"
		send := func(choices []chatChoice) {
			reply.Choices = choices
			io.WriteString(w, "data: ")
			enc.Encode(reply)
			io.WriteString(w, "\n")
			w.(http.Flusher).Flush()
		}
		send([]chatChoice{{Delta: &chatMessage{Role: "assistant"}}})
		send([]chatChoice{{Delta: &chatMessage{Content: answer}}})
		send([]chatChoice{{Delta: &chatMessage{}, FinishReason: &stop}})
		reply.Usage = usage
		send([]chatChoice{})
		io.WriteString(w, "data: [DONE]\n\n")
	}))
}

func measureGateway(baseURL string, requests int) ([]gatewayResult, error) {
	port, ok := strings.CutPrefix(baseURL, "http://127.0.0.1:")
	n, err := strconv.ParseUint(port, 10, 16)
	if !ok || err != nil || n == 0 {
		return nil, fmt.Errorf("expected gateway URL http://127.0.0.1:<port>")
	}
	if requests < 1 {
		return nil, fmt.Errorf("requests must be positive, got %d", requests)
	}
	if gatewayHz <= 0 {
		return nil, fmt.Errorf("QueryPerformanceFrequency failed")
	}
	client := &http.Client{
		Transport:     &http.Transport{MaxIdleConnsPerHost: 32},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Timeout:       15 * time.Second,
	}
	defer client.CloseIdleConnections()

	endpoint := baseURL + gatewayChatPath
	var results []gatewayResult
	for _, stream := range []bool{false, true} {
		for _, concurrency := range []int{1, 8, 32} {
			result := gatewayResult{
				Concurrency: concurrency,
				Stream:      stream,
				LatencyUS:   make([]int64, requests),
				FirstByteUS: make([]int64, requests),
			}
			if err := result.run(client, endpoint, min(concurrency, requests)); err != nil {
				return nil, fmt.Errorf("gateway warmup concurrency=%d stream=%t: %w", concurrency, stream, err)
			}
			if err := result.run(client, endpoint, requests); err != nil {
				return nil, fmt.Errorf("gateway concurrency=%d stream=%t: %w", concurrency, stream, err)
			}
			results = append(results, result)
		}
	}
	return results, nil
}

func (g *gatewayResult) run(client *http.Client, endpoint string, count int) error {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	var next atomic.Int64
	var workers sync.WaitGroup
	start := readCounter(gatewayCounter)
	for range min(g.Concurrency, count) {
		workers.Go(func() {
			for ctx.Err() == nil {
				i := int(next.Add(1) - 1)
				if i >= count {
					return
				}
				if err := g.request(ctx, client, endpoint, i); err != nil {
					cancel(fmt.Errorf("request %d: %w", i+1, err))
					return
				}
			}
		})
	}
	workers.Wait()
	elapsed := readCounter(gatewayCounter) - start
	g.PerSecond = float64(count) * float64(gatewayHz) / float64(elapsed)
	return context.Cause(ctx)
}

func (g *gatewayResult) request(ctx context.Context, client *http.Client, endpoint string, i int) error {
	prompt := fmt.Sprintf("ping-%d-%d", readCounter(gatewayCounter), i)
	body := fmt.Sprintf(`{"model":"localtest/demo","messages":[{"role":"user","content":%q}],"stream":%t}`, prompt, g.Stream)
	var first atomic.Int64
	trace := &httptrace.ClientTrace{
		GotFirstResponseByte: func() { first.CompareAndSwap(0, readCounter(gatewayCounter)) },
	}
	ctx = httptrace.WithClientTrace(ctx, trace)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	start := readCounter(gatewayCounter)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, gatewayBodyLimit+1))
	end := readCounter(gatewayCounter)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %s: %.256s", resp.Status, data)
	}
	firstByte := first.Load()
	if firstByte < start || firstByte > end {
		return fmt.Errorf("missing HTTP first byte timestamp")
	}
	g.LatencyUS[i] = (end - start) * 1_000_000 / gatewayHz
	g.FirstByteUS[i] = (firstByte - start) * 1_000_000 / gatewayHz
	mime, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if g.Stream && !strings.EqualFold(mime, "text/event-stream") {
		return fmt.Errorf("expected text/event-stream, got %q", mime)
	}
	if len(data) > gatewayBodyLimit {
		return fmt.Errorf("response exceeds 1 MiB")
	}
	return checkGatewayReply(data, g.Stream, "relay-ok-"+prompt)
}

func checkGatewayReply(data []byte, stream bool, want string) error {
	if !stream {
		var reply chatReply
		if err := json.Unmarshal(data, &reply); err != nil {
			return fmt.Errorf("invalid completion: %w", err)
		}
		if len(reply.Error) != 0 || len(reply.Choices) != 1 {
			return fmt.Errorf("expected one completion choice, got %.256s", data)
		}
		c := reply.Choices[0]
		if c.Message == nil || c.Message.Content != want || c.FinishReason == nil || *c.FinishReason != "stop" {
			return fmt.Errorf("unexpected completion, want %q, got %.256s", want, data)
		}
		return nil
	}

	var content strings.Builder
	var stopped, done bool
	for line := range bytes.Lines(data) {
		payload, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		if done {
			return fmt.Errorf("SSE data after [DONE]")
		}
		payload = bytes.TrimSpace(payload)
		if bytes.Equal(payload, []byte("[DONE]")) {
			done = true
			continue
		}
		var chunk chatReply
		if err := json.Unmarshal(payload, &chunk); err != nil {
			return fmt.Errorf("invalid SSE chunk: %w", err)
		}
		if len(chunk.Error) != 0 {
			return fmt.Errorf("SSE error: %.256s", chunk.Error)
		}
		if len(chunk.Choices) == 0 && chunk.Usage != nil {
			continue
		}
		if stopped || len(chunk.Choices) != 1 || chunk.Choices[0].Delta == nil {
			return fmt.Errorf("unexpected SSE choice: %.256s", payload)
		}
		choice := chunk.Choices[0]
		content.WriteString(choice.Delta.Content)
		if choice.FinishReason != nil {
			stopped = *choice.FinishReason == "stop"
		}
	}
	if !done || !stopped || content.String() != want {
		return fmt.Errorf("unexpected SSE completion: done=%t stop=%t content=%.256q, want %q", done, stopped, content.String(), want)
	}
	return nil
}
