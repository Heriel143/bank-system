package assistant

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ErrModelUnavailable means the model can't be reached, or failed: the
// customer is offered a person instead.
var ErrModelUnavailable = errors.New("model unavailable")

// A Turn is one message in the model's view of the chat.
type Turn struct {
	Role      string     `json:"role"` // system, user, assistant or tool
	Content   string     `json:"content"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	ToolName  string     `json:"tool_name,omitempty"` // tool turns: whose result this is
}

// A ToolCall is the model asking for one tool, with its arguments.
type ToolCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"arguments"`
}

// A Tool is what the model is told about one tool: JSON Schema parameters.
type Tool struct {
	Name        string
	Description string
	Params      map[string]any
}

// A Reply is the model's answer to one round: text, tool calls, or both.
type Reply struct {
	Text      string
	ToolCalls []ToolCall
}

// A Provider runs the model. Chat streams text to delta as it comes, and
// returns the whole reply. delta may be nil.
type Provider interface {
	Chat(ctx context.Context, turns []Turn, tools []Tool, delta func(string)) (Reply, error)
	Ready(ctx context.Context) error
}

// Ollama runs a model with Ollama's chat API: /api/chat, streamed.
type Ollama struct {
	URL       string // like http://localhost:11434
	Model     string // like qwen3.5
	KeepAlive string // how long Ollama keeps the model loaded after a chat
	Client    *http.Client
}

// NewOllama returns a provider for model on the Ollama at url.
func NewOllama(url, model string) *Ollama {
	return &Ollama{
		URL:       strings.TrimRight(url, "/"),
		Model:     model,
		KeepAlive: "30m",
		Client:    &http.Client{Timeout: 90 * time.Second},
	}
}

type ollamaMessage struct {
	Role      string           `json:"role"`
	Content   string           `json:"content"`
	ToolCalls []ollamaToolCall `json:"tool_calls,omitempty"`
	ToolName  string           `json:"tool_name,omitempty"`
}

type ollamaToolCall struct {
	Function struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"function"`
}

type ollamaTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		Parameters  map[string]any `json:"parameters"`
	} `json:"function"`
}

type ollamaChunk struct {
	Message ollamaMessage `json:"message"`
	Done    bool          `json:"done"`
	Error   string        `json:"error"`
}

// Chat sends the chat to Ollama, thinking off, and reads the stream: lines
// of JSON, each a piece of the reply.
func (o *Ollama) Chat(ctx context.Context, turns []Turn, tools []Tool, delta func(string)) (Reply, error) {
	msgs := make([]ollamaMessage, 0, len(turns))
	for _, t := range turns {
		m := ollamaMessage{Role: t.Role, Content: t.Content, ToolName: t.ToolName}
		for _, c := range t.ToolCalls {
			var oc ollamaToolCall
			oc.Function.Name, oc.Function.Arguments = c.Name, c.Args
			if oc.Function.Arguments == nil {
				oc.Function.Arguments = map[string]any{}
			}
			m.ToolCalls = append(m.ToolCalls, oc)
		}
		msgs = append(msgs, m)
	}
	ts := make([]ollamaTool, 0, len(tools))
	for _, t := range tools {
		var ot ollamaTool
		ot.Type = "function"
		ot.Function.Name, ot.Function.Description, ot.Function.Parameters = t.Name, t.Description, t.Params
		ts = append(ts, ot)
	}
	body, err := json.Marshal(map[string]any{
		"model":      o.Model,
		"messages":   msgs,
		"tools":      ts,
		"stream":     true,
		"think":      false,
		"keep_alive": o.KeepAlive,
		// A bank's answers: little room for invention.
		"options": map[string]any{"temperature": 0.2, "num_ctx": 8192},
	})
	if err != nil {
		return Reply{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.URL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return Reply{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := o.Client.Do(req)
	if err != nil {
		return Reply{}, fmt.Errorf("%w: %v", ErrModelUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return Reply{}, fmt.Errorf("%w: ollama answered %d: %s", ErrModelUnavailable, resp.StatusCode, b)
	}
	var reply Reply
	var text strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		var c ollamaChunk
		if err := json.Unmarshal(sc.Bytes(), &c); err != nil {
			return Reply{}, fmt.Errorf("%w: bad line from ollama: %v", ErrModelUnavailable, err)
		}
		if c.Error != "" {
			return Reply{}, fmt.Errorf("%w: %s", ErrModelUnavailable, c.Error)
		}
		if c.Message.Content != "" {
			text.WriteString(c.Message.Content)
			if delta != nil {
				delta(c.Message.Content)
			}
		}
		for _, tc := range c.Message.ToolCalls {
			reply.ToolCalls = append(reply.ToolCalls, ToolCall{Name: tc.Function.Name, Args: tc.Function.Arguments})
		}
		if c.Done {
			break
		}
	}
	if err := sc.Err(); err != nil {
		return Reply{}, fmt.Errorf("%w: %v", ErrModelUnavailable, err)
	}
	reply.Text = text.String()
	return reply, nil
}

// Ready checks that Ollama answers and has the model.
func (o *Ollama) Ready(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.URL+"/api/show", strings.NewReader(`{"model":`+quote(o.Model)+`}`))
	if err != nil {
		return err
	}
	resp, err := o.Client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrModelUnavailable, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: ollama has no model %s (%d)", ErrModelUnavailable, o.Model, resp.StatusCode)
	}
	return nil
}

// Warm loads the model into memory with a one-token chat, so the first
// customer doesn't wait while it loads.
func (o *Ollama) Warm(ctx context.Context) error {
	body := `{"model":` + quote(o.Model) + `,"messages":[{"role":"user","content":"hi"}],"stream":false,"think":false,"keep_alive":` + quote(o.KeepAlive) + `,"options":{"num_predict":1,"num_ctx":8192}}`
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.URL+"/api/chat", strings.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := o.Client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Scripted is a model for tests and demos without a GPU: it plays back
// replies, one per round, in order. A reply's text streams word by word.
type Scripted struct {
	mu      sync.Mutex
	replies []Reply
	Seen    [][]Turn // every chat it was sent, for tests to inspect
	Down    bool     // answers ErrModelUnavailable, as if Ollama were off
}

// NewScripted returns a model that answers with replies, in order. Once
// they run out, it says it can't help, and suggests a person.
func NewScripted(replies ...Reply) *Scripted { return &Scripted{replies: replies} }

// Add queues more replies.
func (s *Scripted) Add(replies ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replies = append(s.replies, replies...)
}

func (s *Scripted) Chat(ctx context.Context, turns []Turn, _ []Tool, delta func(string)) (Reply, error) {
	s.mu.Lock()
	if s.Down {
		s.mu.Unlock()
		return Reply{}, ErrModelUnavailable
	}
	s.Seen = append(s.Seen, append([]Turn(nil), turns...))
	var r Reply
	if len(s.replies) > 0 {
		r, s.replies = s.replies[0], s.replies[1:]
	} else {
		r = scriptedDefault(turns)
	}
	s.mu.Unlock()
	if delta != nil && r.Text != "" {
		for i, w := range strings.SplitAfter(r.Text, " ") {
			if err := ctx.Err(); err != nil {
				return Reply{}, err
			}
			_ = i
			delta(w)
		}
	}
	return r, nil
}

// scriptedDefault answers when the script has run out: in a demo, it shows
// the customer's accounts once, then says so in words.
func scriptedDefault(turns []Turn) Reply {
	if len(turns) > 0 && turns[len(turns)-1].Role == "user" {
		return Reply{ToolCalls: []ToolCall{{Name: "accounts"}}}
	}
	return Reply{Text: "Here are your accounts. For anything else, a person can help: tap Person."}
}

func (s *Scripted) Ready(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Down {
		return ErrModelUnavailable
	}
	return nil
}
