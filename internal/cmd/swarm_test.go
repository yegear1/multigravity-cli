package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func execSwarmCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newSwarmCmd()
	var out bytes.Buffer
	var errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return out.String(), err
}

func TestSwarmCLICommands(t *testing.T) {
	repo := t.TempDir()

	// create
	out, err := execSwarmCLI(t, "create", "--repo", repo, "--title", "CLI Swarm", "--default-model", "gemini-3.8-flash-low", "--policy", "auto", "--json")
	if err != nil {
		t.Fatalf("swarm create failed: %v (out=%s)", err, out)
	}
	var created map[string]any
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("decode create JSON: %v (out=%s)", err, out)
	}
	swarmID, _ := created["swarm_id"].(string)
	if swarmID == "" {
		t.Fatalf("missing swarm_id: %v", created)
	}

	// list
	out, err = execSwarmCLI(t, "list", "--repo", repo, "--json")
	if err != nil {
		t.Fatalf("swarm list failed: %v", err)
	}
	var listed []map[string]any
	if err := json.Unmarshal([]byte(out), &listed); err != nil || len(listed) != 1 || listed[0]["id"] != swarmID {
		t.Fatalf("unexpected list output: err=%v out=%s", err, out)
	}

	// add
	out, err = execSwarmCLI(t, "add", swarmID, "--repo", repo, "--name", "coder", "--brief", "Write feature", "--paths", "a.go,b.go", "--verify", "go test ./...", "--json")
	if err != nil {
		t.Fatalf("swarm add failed: %v", err)
	}
	if !strings.Contains(out, `"coder"`) {
		t.Fatalf("unexpected add output: %s", out)
	}

	// post
	out, err = execSwarmCLI(t, "post", swarmID, "--repo", repo, "--agent", "coordinator", "--text", "@coder start now", "--json")
	if err != nil {
		t.Fatalf("swarm post failed: %v", err)
	}
	var posted map[string]any
	if err := json.Unmarshal([]byte(out), &posted); err != nil || int(posted["seq"].(float64)) != 2 {
		t.Fatalf("unexpected post output: err=%v out=%s", err, out)
	}

	// read
	out, err = execSwarmCLI(t, "read", swarmID, "--repo", repo, "--since", "1", "--json")
	if err != nil {
		t.Fatalf("swarm read failed: %v", err)
	}
	if !strings.Contains(out, "@coder start now") {
		t.Fatalf("unexpected read output: %s", out)
	}

	// model
	out, err = execSwarmCLI(t, "model", swarmID, "coder", "--repo", repo, "--model", "gemini-3.8-pro-high", "--json")
	if err != nil {
		t.Fatalf("swarm model failed: %v", err)
	}
	if !strings.Contains(out, `"quota_bucket"`) {
		t.Fatalf("unexpected model output: %s", out)
	}

	// status
	out, err = execSwarmCLI(t, "status", swarmID, "--repo", repo, "--json")
	if err != nil {
		t.Fatalf("swarm status failed: %v", err)
	}
	if !strings.Contains(out, "gemini-3.8-pro-high") {
		t.Fatalf("expected updated model in status: %s", out)
	}

	// plan write + read
	planFile := filepath.Join(repo, "plan-input.json")
	planJSON := `{"version":1,"goal":{"title":"CLI Goal","line":"Test plan command"},"tasks":{"coder":"Write feature"},"threads":[{"id":"t1","title":"Main","goal":"Build","tasks":["coder"]}]}`
	if err := os.WriteFile(planFile, []byte(planJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := execSwarmCLI(t, "plan", swarmID, "--repo", repo, "--file", planFile, "--json"); err != nil {
		t.Fatalf("swarm plan --file failed: %v", err)
	}
	out, err = execSwarmCLI(t, "plan", swarmID, "--repo", repo, "--json")
	if err != nil || !strings.Contains(out, "CLI Goal") {
		t.Fatalf("swarm plan read failed: err=%v out=%s", err, out)
	}

	// apply without task/worktree returns explicit error
	if _, err := execSwarmCLI(t, "apply", swarmID, "coder", "--repo", repo, "--dry-run"); err == nil || !strings.Contains(err.Error(), "no task") {
		t.Fatalf("expected 'no task' error from swarm apply, got: %v", err)
	}

	// kill
	out, err = execSwarmCLI(t, "kill", swarmID, "coder", "--repo", repo, "--json")
	if err != nil {
		t.Fatalf("swarm kill failed: %v", err)
	}
	if !strings.Contains(out, `"coder"`) {
		t.Fatalf("unexpected kill output: %s", out)
	}
}
