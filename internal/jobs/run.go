package jobs

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/rexchoppers/trellis/internal/config"
	"github.com/rexchoppers/trellis/internal/gate"
	"github.com/rexchoppers/trellis/internal/mcpconf"
)

func (m *Manager) Start(root, department, agentKey, task string, choice config.ModelChoice) (string, error) {
	choice, err := choice.Clean()
	if err != nil {
		return "", err
	}
	return m.start(root, department, agentKey, task, choice, nil, nil, nil)
}

// The job's own choice wins, then the agent file, then the project's defaults, yours, and Claude Code's settings.
func (m *Manager) choice(root string, job Job, agent config.Agent) config.ModelChoice {
	// The defaults name Claude models, which mean nothing to Codex.
	if agent.Engine == config.Codex {
		return config.ModelChoice{Model: cmp.Or(job.Model, agent.Model), Effort: cmp.Or(job.Effort, agent.Effort)}
	}
	var defaults config.ModelChoice
	if m.Defaults != nil {
		defaults = m.Defaults(root)
	}
	return config.ModelChoice{Model: cmp.Or(job.Model, agent.Model, defaults.Model), Effort: cmp.Or(job.Effort, agent.Effort, defaults.Effort)}
}

func (m *Manager) Choose(root, id string, choice config.ModelChoice) error {
	choice, err := choice.Clean()
	if err != nil {
		return err
	}
	release, ok := beginOperation(root, id, false)
	if !ok {
		return errors.New("This job is finishing")
	}
	defer release()
	job, err := m.update(root, id, func(j *Job) {
		if !j.Over() {
			j.Model, j.Effort = choice.Model, choice.Effort
		}
	})
	if err != nil {
		return err
	}
	if job.Over() {
		return errors.New("This job is finished")
	}
	m.changed(root, id)
	return nil
}

func busy(root, department, agent string) (int, error) {
	list, err := List(root)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, job := range list {
		if job.Department == department && job.Agent == agent && (job.State == Working || job.State == NeedsYou) {
			count++
		}
	}
	return count, nil
}

func (m *Manager) start(root, department, agentKey, task string, choice config.ModelChoice, from *Origin, data map[string]string, parent *Link) (string, error) {
	d, agent, err := findAgent(root, department, agentKey)
	if err != nil {
		return "", err
	}
	count, err := busy(root, department, agentKey)
	if err != nil {
		return "", err
	}
	if agent.Desks.Full(count) {
		return "", fmt.Errorf("%s has no free desk", agent.Name)
	}
	if err := ensureIgnored(root); err != nil {
		return "", err
	}
	task = strings.TrimSpace(task)
	job := Job{ID: NewID(), Department: department, Agent: agentKey, Task: task, State: Working, Session: newSession(), Model: choice.Model, Effort: choice.Effort, Created: time.Now().UTC(), From: from, Parent: parent, Progress: newProgress(agent)}
	if agent.Worktree && agent.Branches == "own" {
		dir, base, err := addOwnWorktree(root, job.ID)
		if err != nil {
			return "", err
		}
		job.Worktree, job.Base = dir, base
	} else if agent.Worktree {
		dir, branch, base, err := addWorktree(root, job.ID)
		if err != nil {
			return "", err
		}
		job.Worktree, job.Branch, job.Base = dir, branch, base
	}
	if err := Save(root, job); err != nil {
		return "", err
	}
	if from != nil {
		m.say(root, job.ID, Entry{From: "trellis", Kind: "event", Text: from.Agent, Outcome: from.Event, Data: data})
	} else if parent != nil {
		m.say(root, job.ID, Entry{From: "parent", Kind: "task", By: parent.Name, Text: task})
	} else {
		m.say(root, job.ID, Entry{From: "you", Kind: "task", Text: task})
	}
	first := task
	if first == "" {
		first = "No task was given. Choose the most useful thing to do for your role right now, say why, and do it."
	}
	if err := m.run(root, job, d, agent, first); err != nil {
		return job.ID, err
	}
	return job.ID, nil
}

func (m *Manager) run(root string, job Job, d config.Department, agent config.Agent, first string) error {
	servers, err := mcpconf.Discover(m.Home, root)
	if err != nil {
		return m.fail(root, job.ID, err.Error())
	}
	project, _, err := config.LoadProject(root)
	if err != nil {
		return m.fail(root, job.ID, err.Error())
	}
	names := config.NamesOf(project)
	known := make([]string, 0, len(servers))
	for name := range servers {
		known = append(known, name)
	}
	if missing := agent.Nicknames(known, names); len(missing) > 0 {
		m.note(root, job.ID, fmt.Sprintf("%s's permissions mention %s, but this project has no MCP server by that name. Map it under mcp: in .trellis/trellis.yaml, for example %s: <server>.", agent.Name, strings.Join(missing, ", "), missing[0]))
	}
	dir := root
	if job.Worktree != "" {
		dir = job.Worktree
	}
	l := &live{root: root, id: job.ID, department: d, agent: agent, names: names, token: gate.NewToken(), dir: dir, choice: m.choice(root, job, agent),
		waits: map[int]chan string{}, once: map[string]bool{}, calls: map[string]call{}}
	// Only the MCP servers the agent's rules mention: every server is a process, and most agents use one or two.
	used := map[string]mcpconf.Server{}
	for name, server := range servers {
		if agent.UsesServer(name, names) {
			used[name] = server
		}
	}
	configPath, err := writeMCPConfig(Dir(root, job.ID), used, m.Gate.URL(l.token))
	if err != nil {
		return m.fail(root, job.ID, err.Error())
	}
	tools := append(slices.Clone(gate.Tools), gate.FreshSession)
	if len(agent.Outcomes) > 0 {
		tools = append(tools, gate.Finish, gate.Publish)
	}
	if len(agent.Steps) > 0 {
		tools = append(tools, gate.Step)
	}
	if len(agent.Delegates) > 0 {
		tools = append(tools, gate.Delegate, gate.Message)
	}
	if agent.Every != "" {
		tools = append(tools, gate.Rest)
	}
	if agent.Lists(config.ArtifactTool) {
		tools = append(tools, gate.Artifact)
	}
	m.Gate.Register(l.token, tools, func(name string, args json.RawMessage) (string, error) {
		return m.tool(l, name, args)
	})
	// --setting-sources "" also drops the project's CLAUDE.md; adding the job folder as a directory loads it (and its @ imports) without the project's settings or hooks.
	engine, name, argv, onLine := "Claude Code", "claude", append(args(job, d, agent, l.choice, configPath, dir), "--add-dir", dir), func(line []byte) { m.line(l, line) }
	if agent.Engine == config.Codex {
		var skipped []string
		l.codex = &codexState{effort: l.choice.Effort, items: map[string]codexItem{}, pending: map[string]codexItem{}}
		engine, name, onLine = "Codex", "codex", func(line []byte) { m.codexLine(l, line) }
		if argv, skipped = codexArgs(used, m.Gate.URL(l.token)); len(skipped) > 0 {
			m.note(root, job.ID, fmt.Sprintf("Codex can't be given these MCP servers as they are set up: %s.", strings.Join(skipped, ", ")))
		}
	}
	log, err := os.OpenFile(filepath.Join(Dir(root, job.ID), name+".jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		m.Gate.Revoke(l.token)
		return m.fail(root, job.ID, err.Error())
	}
	sess, err := startSession(name, dir, argv, log, onLine, func(err error) {
		_ = log.Close()
		m.exited(l, err)
	})
	if err != nil {
		_ = log.Close()
		m.Gate.Revoke(l.token)
		if errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "executable file not found") {
			if job.Started {
				reason := fmt.Sprintf("%s isn't installed or isn't on your PATH. Install it and run %s once to log in. Send a message to pick the job back up.", engine, name)
				if _, err := m.update(root, job.ID, func(j *Job) {
					j.State, j.Reason, j.Doing = NeedsYou, ForStopped, ""
				}); err != nil {
					return err
				}
				m.note(root, job.ID, reason)
				return errors.New(reason)
			}
			return m.fail(root, job.ID, fmt.Sprintf("%s isn't installed or isn't on your PATH. Install it, run %s once to log in, then start the job again.", engine, name))
		}
		return m.fail(root, job.ID, err.Error())
	}
	l.sess = sess
	if l.codex != nil {
		sess.deliver = func(text string) error { return m.codexSend(l, text) }
		if err := m.codexOpen(l, job, d, agent); err != nil {
			m.stop(l)
			return m.fail(root, job.ID, err.Error())
		}
	}
	m.mu.Lock()
	if m.live == nil {
		m.live = map[string]*live{}
	}
	m.live[job.ID] = l
	m.mu.Unlock()
	_, _ = m.update(root, job.ID, func(j *Job) {
		// A Codex session only counts as started once Codex has named its thread, which is what a resume asks for.
		j.Started, j.State, j.Reason, j.Doing = j.Started || l.codex == nil, Working, "", "Thinking"
	})
	m.changed(root, job.ID)
	return l.send(first)
}

func writeMCPConfig(dir string, servers map[string]mcpconf.Server, gateURL string) (string, error) {
	all := map[string]json.RawMessage{}
	for name, server := range servers {
		all[name] = server.Config
	}
	// Claude Code drops an MCP call silent for 5 minutes; permission and artifact calls wait far longer.
	trellis, _ := json.Marshal(map[string]any{"type": "http", "url": gateURL, "timeout": 86400000})
	all["trellis"] = trellis
	raw, err := json.MarshalIndent(map[string]any{"mcpServers": all}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "mcp.json")
	return path, os.WriteFile(path, raw, 0o600)
}

func (m *Manager) Send(root, id, text string) error {
	text = strings.TrimSpace(text)
	return m.deliver(root, id, Entry{From: "you", Kind: "message", Text: text}, text)
}

func (m *Manager) deliver(root, id string, entry Entry, text string) error {
	if strings.TrimSpace(entry.Text) == "" {
		return errors.New("Write a message first")
	}
	release, ok := beginOperation(root, id, false)
	if !ok {
		return errors.New("This job is finishing")
	}
	defer release()
	job, err := Load(root, id)
	if err != nil {
		return err
	}
	if job.Over() {
		return errors.New("This job is finished")
	}
	m.say(root, id, entry)
	l := m.liveJob(id)
	// A new model or effort needs a new process. The conversation carries over, and a turn in flight is left to finish.
	if l != nil && l.idle() && l.choice != m.choice(root, job, l.agent) {
		m.stop(l)
		l = nil
	}
	if l != nil {
		_, _ = m.update(root, id, func(j *Job) {
			if j.Reason != ForPermission {
				j.State, j.Reason, j.Doing = Working, "", "Thinking"
			}
			// Your reply reopens the question of how the job ends; the agent proposes again.
			j.Outcome, j.Data = "", nil
		})
		m.changed(root, id)
		return l.send(text)
	}
	d, agent, err := findAgent(root, job.Department, job.Agent)
	if err != nil {
		return err
	}
	return m.run(root, job, d, agent, text)
}
