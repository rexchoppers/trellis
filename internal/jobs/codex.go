package jobs

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/rexchoppers/trellis/internal/config"
	"github.com/rexchoppers/trellis/internal/mcpconf"
)

// Codex runs as its app server: JSON-RPC over stdio, one thread per job, one turn per message. It asks before every
// command, file change and MCP call, and Trellis answers from the agent's rules or passes the question to the human.
type codexState struct {
	mu     sync.Mutex
	next   int
	thread string
	turn   bool
	// Messages waiting for the thread to open or for the turn in flight to end.
	queued []string
	effort string
	// Tool calls by item id, and the latest per MCP server, for the approval request that follows each.
	items   map[string]codexItem
	pending map[string]codexItem
}

type codexItem struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Command   string          `json:"command"`
	Output    string          `json:"aggregatedOutput"`
	Status    string          `json:"status"`
	Server    string          `json:"server"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Result    json.RawMessage `json:"result"`
	Summary   []string        `json:"summary"`
	Changes   []struct {
		Path string `json:"path"`
	} `json:"changes"`
}

const (
	codexOpening = 1
	codexThread  = 2
)

var mcpName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

var shellWrap = regexp.MustCompile(`^(?:\S*/)?(?:zsh|bash|sh) -l?c (.+)$`)

// Codex reports a command inside the shell it runs it with; the agent's rules are written against the command itself.
func unwrapShell(command string) string {
	match := shellWrap.FindStringSubmatch(strings.TrimSpace(command))
	if match == nil {
		return command
	}
	inner := match[1]
	if len(inner) >= 2 && inner[0] == '\'' && inner[len(inner)-1] == '\'' {
		return strings.ReplaceAll(inner[1:len(inner)-1], `'\''`, `'`)
	}
	if unquoted, err := strconv.Unquote(inner); err == nil {
		return unquoted
	}
	return inner
}

func codexArgs(servers map[string]mcpconf.Server, gateURL string) ([]string, []string) {
	out := []string{"app-server",
		"-c", "mcp_servers.trellis.url=" + strconv.Quote(gateURL),
		// A permission or check-in can wait on the human for hours.
		"-c", "mcp_servers.trellis.tool_timeout_sec=86400"}
	var skipped []string
	for name, server := range servers {
		var conf struct {
			URL     string            `json:"url"`
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		}
		_ = json.Unmarshal(server.Config, &conf)
		key := "mcp_servers." + name
		switch {
		case !mcpName.MatchString(name):
			skipped = append(skipped, name)
		case conf.URL != "":
			out = append(out, "-c", key+".url="+strconv.Quote(conf.URL))
		case conf.Command != "":
			list, _ := json.Marshal(append([]string{}, conf.Args...))
			out = append(out, "-c", key+".command="+strconv.Quote(conf.Command), "-c", key+".args="+string(list))
			for name, value := range conf.Env {
				out = append(out, "-c", key+".env."+name+"="+strconv.Quote(value))
			}
		default:
			skipped = append(skipped, name)
		}
	}
	slices.Sort(skipped)
	return out, skipped
}

func (l *live) codexWrite(message map[string]any) error {
	message["jsonrpc"] = "2.0"
	raw, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return l.sess.write(raw)
}

func (m *Manager) codexOpen(l *live, job Job, d config.Department, agent config.Agent) error {
	if err := l.codexWrite(map[string]any{"id": codexOpening, "method": "initialize", "params": map[string]any{"clientInfo": map[string]string{"name": "trellis", "version": "1"}}}); err != nil {
		return err
	}
	if err := l.codexWrite(map[string]any{"method": "initialized"}); err != nil {
		return err
	}
	// Codex reads AGENTS.md itself. untrusted makes it ask before every command, so the agent's rules decide each one.
	params := map[string]any{"cwd": l.dir, "sandbox": "workspace-write", "approvalPolicy": "untrusted", "developerInstructions": systemPrompt(job, d, agent, l.dir, false)}
	if l.choice.Model != "" {
		params["model"] = l.choice.Model
	}
	method := "thread/start"
	if job.Started {
		method, params["threadId"] = "thread/resume", job.Session
	}
	return l.codexWrite(map[string]any{"id": codexThread, "method": method, "params": params})
}

func (m *Manager) codexSend(l *live, text string) error {
	c := l.codex
	c.mu.Lock()
	if c.thread == "" || c.turn {
		c.queued = append(c.queued, text)
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()
	return m.codexTurn(l, text)
}

func (m *Manager) codexTurn(l *live, text string) error {
	c := l.codex
	c.mu.Lock()
	c.turn = true
	c.next++
	id := codexThread + c.next
	params := map[string]any{"threadId": c.thread, "input": []map[string]string{{"type": "text", "text": text}}}
	if c.effort != "" {
		params["effort"] = c.effort
	}
	c.mu.Unlock()
	return l.codexWrite(map[string]any{"id": id, "method": "turn/start", "params": params})
}

func (m *Manager) codexNext(l *live) {
	c := l.codex
	c.mu.Lock()
	c.turn = false
	var text string
	if len(c.queued) > 0 {
		text, c.queued = c.queued[0], c.queued[1:]
	}
	c.mu.Unlock()
	if text != "" {
		_ = m.codexTurn(l, text)
	}
}

func (m *Manager) codexLine(l *live, raw []byte) {
	var message struct {
		ID     *json.RawMessage `json:"id"`
		Method string           `json:"method"`
		Params json.RawMessage  `json:"params"`
		Result json.RawMessage  `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &message) != nil {
		return
	}
	c := l.codex
	switch {
	case message.Method != "" && message.ID != nil:
		go m.codexAsk(l, *message.ID, message.Method, message.Params)
	case message.Method != "":
		m.codexEvent(l, message.Method, message.Params)
	case message.ID != nil && string(*message.ID) == strconv.Itoa(codexThread):
		if message.Error != nil {
			m.note(l.root, l.id, "Codex couldn't open the session: "+shorten(message.Error.Message, 300))
			m.needsYou(l, ForStopped)
			return
		}
		var opened struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		_ = json.Unmarshal(message.Result, &opened)
		c.mu.Lock()
		c.thread = opened.Thread.ID
		c.mu.Unlock()
		_, _ = m.update(l.root, l.id, func(j *Job) { j.Session, j.Started = opened.Thread.ID, true })
		m.codexNext(l)
	case message.Error != nil:
		m.note(l.root, l.id, "Codex: "+shorten(message.Error.Message, 300))
		if message.ID != nil && string(*message.ID) != strconv.Itoa(codexOpening) {
			// A turn that never started has no end to wait for.
			m.turnEnded(l, false, "")
			m.codexNext(l)
		}
	}
}

func (m *Manager) codexEvent(l *live, method string, params json.RawMessage) {
	var event struct {
		Item codexItem `json:"item"`
		Turn struct {
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		WillRetry bool `json:"willRetry"`
	}
	_ = json.Unmarshal(params, &event)
	it, c := event.Item, l.codex
	switch method {
	case "turn/started":
		m.setDoing(l, "Thinking")
		m.tookUp(l)
	case "item/started":
		c.mu.Lock()
		c.items[it.ID] = it
		if it.Type == "mcpToolCall" {
			c.pending[it.Server] = it
		}
		c.mu.Unlock()
		switch {
		case it.Type == "commandExecution":
			m.setDoing(l, "Running a command")
			m.say(l.root, l.id, Entry{From: "agent", Kind: "step", Tool: "Bash", Input: shorten(unwrapShell(it.Command), 160)})
		case it.Type == "fileChange" && len(it.Changes) > 0:
			m.setDoing(l, "Writing code")
			m.say(l.root, l.id, Entry{From: "agent", Kind: "step", Tool: "Edit", Input: subject(l.dir, pathInput(it.Changes[0].Path))})
		case it.Type == "mcpToolCall" && it.Server != "trellis":
			m.setDoing(l, "Using "+it.Server)
			m.say(l.root, l.id, Entry{From: "agent", Kind: "step", Tool: it.Server + " " + it.Tool, Input: subject(l.dir, it.Arguments)})
		}
	case "item/completed":
		switch it.Type {
		case "agentMessage":
			if text := strings.TrimSpace(it.Text); text != "" {
				l.mu.Lock()
				l.lastText = text
				l.mu.Unlock()
				m.say(l.root, l.id, Entry{From: "agent", Kind: "text", Text: text})
			}
		case "reasoning":
			if thought := strings.TrimSpace(strings.Join(it.Summary, "\n\n")); thought != "" {
				m.say(l.root, l.id, Entry{From: "agent", Kind: "thinking", Text: thought})
			}
		case "commandExecution":
			input, _ := json.Marshal(map[string]string{"command": unwrapShell(it.Command)})
			m.produced(l, call{name: "Bash", input: input}, it.Output)
		case "fileChange":
			if it.Status == "completed" {
				for _, change := range it.Changes {
					m.produced(l, call{name: "Edit", input: pathInput(change.Path)}, "")
				}
			}
		case "mcpToolCall":
			if it.Server != "trellis" {
				m.produced(l, call{name: "mcp__" + it.Server + "__" + it.Tool, input: it.Arguments}, string(it.Result))
			}
		}
	case "turn/completed":
		failed, reason := event.Turn.Status == "failed", ""
		if event.Turn.Error != nil {
			reason = event.Turn.Error.Message
		}
		m.turnEnded(l, failed, reason)
		m.codexNext(l)
	case "error":
		if !event.WillRetry && event.Error.Message != "" {
			m.note(l.root, l.id, "Codex: "+shorten(event.Error.Message, 300))
		}
	}
}

func pathInput(path string) json.RawMessage {
	raw, _ := json.Marshal(map[string]string{"file_path": path})
	return raw
}

func (m *Manager) allowed(l *live, tool string, input json.RawMessage) bool {
	var answer struct {
		Behavior string `json:"behavior"`
	}
	_ = json.Unmarshal([]byte(m.permission(l, tool, input)), &answer)
	return answer.Behavior == "allow"
}

// Blocks while the human decides, so each request is answered on its own goroutine.
func (m *Manager) codexAsk(l *live, id json.RawMessage, method string, params json.RawMessage) {
	var ask struct {
		Command string `json:"command"`
		ItemID  string `json:"itemId"`
		Server  string `json:"serverName"`
	}
	_ = json.Unmarshal(params, &ask)
	c := l.codex
	c.mu.Lock()
	item, pending := c.items[ask.ItemID], c.pending[ask.Server]
	c.mu.Unlock()
	decision := func(ok bool) map[string]any {
		if ok {
			return map[string]any{"decision": "accept"}
		}
		return map[string]any{"decision": "decline"}
	}
	var result map[string]any
	switch method {
	case "item/commandExecution/requestApproval":
		input, _ := json.Marshal(map[string]string{"command": unwrapShell(ask.Command)})
		result = decision(m.allowed(l, "Bash", input))
	case "item/fileChange/requestApproval":
		ok := len(item.Changes) > 0
		for _, change := range item.Changes {
			ok = ok && m.allowed(l, "Edit", pathInput(change.Path))
		}
		result = decision(ok)
	case "mcpServer/elicitation/request":
		ok := ask.Server == "trellis" || (pending.Tool != "" && m.allowed(l, "mcp__"+ask.Server+"__"+pending.Tool, pending.Arguments))
		result = map[string]any{"action": "decline"}
		if ok {
			result = map[string]any{"action": "accept", "content": map[string]any{}}
		}
	default:
		_ = l.codexWrite(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": fmt.Sprintf("Trellis does not answer %s", method)}})
		return
	}
	_ = l.codexWrite(map[string]any{"id": id, "result": result})
}
