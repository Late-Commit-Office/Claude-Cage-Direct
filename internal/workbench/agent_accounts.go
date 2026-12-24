package workbench

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sync"
	"time"

	"al.essio.dev/pkg/shellescape"
)

// Accounts of other vendors' agent CLIs. They live only in the guest, in
// folders owned by the cage-agent helper; the host sees names and whether each
// is signed in, never credentials. See docs/fork/PLAN-other-ai-accounts.md.

//go:embed agent-accounts.py
var agentAccountsHelper string

var (
	agentAccountID         = regexp.MustCompile(`^[a-z0-9]{1,32}/[a-z0-9][a-z0-9_-]{0,31}$`)
	agentHomeEnv           = regexp.MustCompile(`^[A-Z][A-Z0-9_]*_HOME$`)
	errAgentAccountUnknown = errors.New("AI account is not signed in; run cage-agent list in a terminal")
)

type agentAccount struct {
	ID           string `json:"id"`
	ProviderName string `json:"provider_name"`
	Label        string `json:"label"`
	Ready        bool   `json:"ready"`
	HomeEnv      string `json:"home_env"` // names the CLI's config home variable
}

func (a agentAccount) title() string { return a.ProviderName + " · " + a.Label }

// agentAccountState remembers the last list, so a terminal can only be asked
// to run an account the guest reported as signed in.
type agentAccountState struct {
	mu    sync.Mutex
	ready []agentAccount
}

// agentAccountsCommand installs the helper from standard input when the guest
// has a different version, then lists the accounts.
func agentAccountsCommand() string {
	const bootstrap = `import hashlib,os,pathlib,sys,tempfile
data=sys.stdin.buffer.read()
if hashlib.sha256(data).hexdigest()!=sys.argv[1]: sys.exit(1)
p=pathlib.Path.home()/".local/bin/cage-agent"
if not p.is_file() or p.read_bytes()!=data or not os.access(p,os.X_OK):
 p.parent.mkdir(parents=True,exist_ok=True)
 with tempfile.NamedTemporaryFile(dir=p.parent,prefix=".cage-agent-",delete=False) as f:
  f.write(data)
 os.chmod(f.name,0o755)
 os.replace(f.name,p)
os.execv(sys.executable,[sys.executable,"-I",str(p),"list","--json"])`
	return shellescape.QuoteCommand([]string{"python3", "-I", "-c", bootstrap, fmt.Sprintf("%x", sha256.Sum256([]byte(agentAccountsHelper)))})
}

func (s *Server) refreshAgentAccounts(ctx context.Context) ([]agentAccount, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// The helper's own error text stays in the guest.
	data, _, err := s.link().QuickInput(ctx, agentAccountsCommand(), []byte(agentAccountsHelper), 64<<10)
	if err != nil {
		return nil, errors.New("could not list AI accounts")
	}
	var found []agentAccount
	if err := json.Unmarshal(data, &found); err != nil {
		return nil, errors.New("could not list AI accounts")
	}
	ready := []agentAccount{}
	for _, account := range found {
		if account.Ready && agentAccountID.MatchString(account.ID) && agentHomeEnv.MatchString(account.HomeEnv) {
			ready = append(ready, account)
		}
	}
	s.agentAccounts.mu.Lock()
	s.agentAccounts.ready = ready
	s.agentAccounts.mu.Unlock()
	return ready, nil
}

func (s *Server) listAgentAccounts(w http.ResponseWriter, r *http.Request) {
	if !s.vmRunning() {
		jsonReply(w, []agentAccount{})
		return
	}
	ready, err := s.refreshAgentAccounts(r.Context())
	if err != nil {
		requestError(w, err)
		return
	}
	jsonReply(w, ready)
}

// agentTerminalScript makes an ordinary terminal start an agent first. shell is
// the script the terminal would have run, and still runs when the agent exits. It
// keeps the account's home, so the CLI's own "codex resume <id>" hint works there.
// Without an agent account it is returned unchanged.
func (s *Server) agentTerminalScript(input *terminalRequest, workspace, shell string) (string, error) {
	if input.AgentAccountID == "" {
		return shell, nil
	}
	if input.Kind != "shell" {
		return "", errors.New("AI accounts need an ordinary terminal")
	}
	s.agentAccounts.mu.Lock()
	defer s.agentAccounts.mu.Unlock()
	for _, account := range s.agentAccounts.ready {
		if account.ID == input.AgentAccountID {
			input.agentTitle = account.title()
			// Both parts are limited to characters the shell leaves alone.
			home := "export " + account.HomeEnv + `="$HOME/.cage-agents/` + account.ID + `"; `
			run := home + `"$HOME/.local/bin/cage-agent" run ` + shellescape.Quote(account.ID) + "; " + shell
			return terminalEnvironment(guestPath(workspace), input.sessionEnvID) + "bash -lic " + shellescape.Quote(run), nil
		}
	}
	return "", errAgentAccountUnknown
}
