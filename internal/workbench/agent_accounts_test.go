//go:build !windows

package workbench

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"al.essio.dev/pkg/shellescape"
	"github.com/Lee-xeo/Claude-Cage/internal/controlapi"
)

const fakeAgentCLI = `#!/bin/sh
if [ "$1 $2" = "login status" ]; then echo private-output; test -f "$CODEX_HOME/auth.json"; exit; fi
echo "agent home=$CODEX_HOME cwd=$PWD args=$*"
`

// agentGuest connects s to a control session on this machine with its own
// home, holding one signed-in and one signed-out account.
func agentGuest(t *testing.T, s *Server) string {
	t.Helper()
	for _, name := range []string{"python3", "bash"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skip(name + " is unavailable")
		}
	}
	if exec.Command("python3", "-I", "-c", "import tomllib").Run() != nil {
		t.Skip("the helper needs Python 3.11, which the guest has")
	}
	home, _ := filepath.EvalSymlinks(t.TempDir())
	for path, text := range map[string]string{
		// macOS resets PATH in login shells, which would find its older Python.
		".bash_profile":                       "export " + shellescape.Quote(agentGuestPath(home)) + "\n",
		".local/bin/codex":                    fakeAgentCLI,
		".cage-agents/codex/work/auth.json":   "private-credential",
		".cage-agents/codex/out/config.toml":  "",
		".cage-agents/codex/Bad Name/any.txt": "",
	} {
		path = filepath.Join(home, path)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0755); err != nil {
			t.Fatal(err)
		}
	}
	command := func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "python3", "-I", "-u", "-c", guestSessionServer)
		cmd.Env = []string{"HOME=" + home, agentGuestPath(home), "LANG=C.UTF-8"}
		return cmd
	}
	t.Cleanup(s.link().session.close)
	if _, sent, err := s.link().session.run(t.Context(), t.Context(), command, "true"); err != nil || !sent {
		t.Fatalf("opening control connection: sent=%v err=%v", sent, err)
	}
	return home
}

// The fake CLI comes first, ahead of a real one installed on this machine.
func agentGuestPath(home string) string {
	return "PATH=" + filepath.Join(home, ".local/bin") + ":" + os.Getenv("PATH")
}

func TestAgentAccountsInstallHelperAndListOnlyReady(t *testing.T) {
	s := testServer(t)
	home := agentGuest(t, s)
	helper := filepath.Join(home, ".local/bin/cage-agent")
	for _, before := range []string{"missing", "outdated", "current"} {
		if before == "outdated" {
			if err := os.WriteFile(helper, []byte("old"), 0644); err != nil {
				t.Fatal(err)
			}
		}
		ready, err := s.refreshAgentAccounts(t.Context())
		if err != nil {
			t.Fatalf("%s helper: %v", before, err)
		}
		if len(ready) != 1 || ready[0].ID != "codex/work" || ready[0].title() != "Codex · work" {
			t.Fatalf("%s helper: %+v", before, ready)
		}
		installed, err := os.ReadFile(helper)
		if err != nil || string(installed) != agentAccountsHelper {
			t.Fatalf("%s helper was not installed intact: %v", before, err)
		}
		if info, err := os.Stat(helper); err != nil || info.Mode().Perm() != 0755 {
			t.Fatalf("%s helper mode: %v %v", before, info.Mode(), err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".local/bin/.cage-agent-*")); len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
}

func TestAgentAccountsRouteIsEmptyWithoutEnvironment(t *testing.T) {
	s := testServer(t)
	w := httptest.NewRecorder()
	s.listAgentAccounts(w, httptest.NewRequest(http.MethodGet, "/api/agent-accounts", nil))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
}

func TestAgentTerminalScript(t *testing.T) {
	s := testServer(t)
	s.agentAccounts.ready = []agentAccount{{ID: "codex/work", ProviderName: "Codex", Label: "Büro", Ready: true, HomeEnv: "CODEX_HOME"}}
	request := func(kind, id string) *terminalRequest {
		return &terminalRequest{TerminalRequest: controlapi.TerminalRequest{Kind: kind}, AgentAccountID: id}
	}
	for _, kind := range []string{"", "shell", "claude", "claude-login"} {
		input := request(kind, "")
		if script, err := s.agentTerminalScript(input, "/work", "unchanged"); err != nil || script != "unchanged" || input.agentTitle != "" {
			t.Fatalf("%q terminal changed: %q %v", kind, script, err)
		}
	}
	for _, input := range []*terminalRequest{request("claude", "codex/work"), request("", "codex/work"),
		request("shell", "codex/other"), request("shell", "codex/work; id"), request("shell", "../work")} {
		if script, err := s.agentTerminalScript(input, "/work", "shell"); err == nil {
			t.Errorf("%q %q accepted: %s", input.Kind, input.AgentAccountID, script)
		}
	}
	input := request("shell", "codex/work")
	if _, err := s.agentTerminalScript(input, "/work", "shell"); err != nil || input.agentTitle != "Codex · Büro" {
		t.Fatalf("title %q: %v", input.agentTitle, err)
	}
}

// Runs the generated script: the agent gets its account and project folder,
// and the ordinary shell script still follows it, on the same account.
func TestAgentTerminalScriptRunsAgentThenShell(t *testing.T) {
	s := testServer(t)
	home := agentGuest(t, s)
	if _, err := s.refreshAgentAccounts(t.Context()); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(home, "a project's folder")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	input := &terminalRequest{TerminalRequest: controlapi.TerminalRequest{Kind: "shell"}, AgentAccountID: "codex/work", sessionEnvID: "session-id"}
	script, err := s.agentTerminalScript(input, project, terminalEnvironment(project, "session-id")+`sh -c 'echo "shell cwd=$PWD id=$TERM_SESSION_ID"; codex resume'`)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", "-c", script)
	cmd.Env = []string{"HOME=" + home, agentGuestPath(home), "LANG=C.UTF-8"}
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	agent := "agent home=" + filepath.Join(home, ".cage-agents/codex/work") + " cwd=" + project + " args=\n"
	// Typing the CLI's name in that shell still means this account.
	shell := "shell cwd=" + project + " id=session-id\n" + strings.Replace(agent, "args=", "args=resume", 1)
	if !strings.HasSuffix(string(output), agent+shell) {
		t.Fatalf("got %q, want %q", output, agent+shell)
	}
}

func TestAgentTerminalSessionNamesItsAccount(t *testing.T) {
	var manager terminalManager
	for _, input := range []terminalRequest{{}, {AgentAccountID: "codex/work", agentTitle: "Codex · work"}} {
		session, _ := startControlledRequest(t, &manager, input, "shell")
		want := input.agentTitle
		if want == "" {
			want = "终端 1"
		}
		if got := session.summary(); got["title"] != want || got["agent_account_id"] != input.AgentAccountID || got["kind"] != "shell" {
			t.Errorf("summary for %q: %v", input.AgentAccountID, got)
		}
	}
}
