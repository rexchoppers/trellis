package jobs

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/rexchoppers/trellis/internal/config"
	"github.com/rexchoppers/trellis/internal/gate"
)

func TestMissingEngineDuringResume(t *testing.T) {
	for _, engine := range []string{"", config.Codex} {
		name := "claude"
		if engine == config.Codex {
			name = "codex"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			department := config.Department{Key: "dev", Name: "Development"}
			agent := config.Agent{Key: "worker", Name: "Worker", Engine: engine}
			if err := config.SaveAgent(root, department.Key, agent); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, ".trellis", "departments", department.Key, "department.yaml"), []byte("name: Development\n"), 0644); err != nil {
				t.Fatal(err)
			}
			m := &Manager{Home: t.TempDir(), Gate: gate.New()}
			for _, started := range []bool{false, true} {
				job := Job{ID: NewID(), Department: department.Key, Agent: agent.Key, State: NeedsYou, Reason: ForStopped, Doing: "Thinking", Started: started, Session: newSession()}
				if err := Save(root, job); err != nil {
					t.Fatal(err)
				}
				if err := m.Send(root, job.ID, "first attempt"); err == nil {
					t.Fatal("expected missing-engine error")
				}
				got, err := Load(root, job.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got.Session != job.Session || got.Started != started {
					t.Fatalf("session changed: %+v", got)
				}
				if !started {
					if got.State != Failed || !got.Over() {
						t.Fatalf("initial start should still fail: %+v", got)
					}
					continue
				}
				if got.State != NeedsYou || got.Reason != ForStopped || got.Over() || got.Doing != "" {
					t.Fatalf("started job must remain resumable: %+v", got)
				}
				entries, err := Thread(root, job.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(entries) < 2 || !strings.Contains(entries[len(entries)-1].Text, "Send a message") {
					t.Fatalf("missing retry instruction: %+v", entries)
				}
				if engine == config.Codex || runtime.GOOS == "windows" {
					continue
				}
				script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > resumed-args\nIFS= read -r line\nprintf '%s\\n' \"$line\" > resumed-message\nwhile IFS= read -r line; do :; done\n"
				if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0755); err != nil {
					t.Fatal(err)
				}
				if err := m.Send(root, job.ID, "second attempt"); err != nil {
					t.Fatal(err)
				}
				l := m.liveJob(job.ID)
				if l == nil {
					t.Fatal("no live resumed job")
				}
				t.Cleanup(func() { m.stop(l) })
				deadline := time.Now().Add(3 * time.Second)
				for {
					message, err := os.ReadFile(filepath.Join(root, "resumed-message"))
					if err == nil && strings.Contains(string(message), "second attempt") {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("stub did not receive resumed message")
					}
					time.Sleep(10 * time.Millisecond)
				}
				args, err := os.ReadFile(filepath.Join(root, "resumed-args"))
				if err != nil || !strings.Contains(string(args), "--resume\n"+job.Session+"\n") {
					t.Fatalf("expected same session resume, got %s (%v)", args, err)
				}
			}
		})
	}
}
