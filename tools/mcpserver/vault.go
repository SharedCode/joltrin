package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/sharedcode/joltrin/v5/netguard"
	"github.com/sharedcode/joltrin/v5/pgpkit"
)

// maxVaultBody caps how much of a response use_sealed_secret returns.
const maxVaultBody = 64 << 10

// VaultAction is one HTTPS call the vault may make with a sealed secret. The
// agent picks an action by name and cannot change where it goes: the URL, the
// method and the header that carries the secret are fixed here by the operator.
type VaultAction struct {
	Method string `json:"method"` // default GET
	URL    string `json:"url"`    // must be https
	Header string `json:"header"` // header that carries the secret, e.g. Authorization
	Prefix string `json:"prefix"` // put before the secret, e.g. "Bearer "
}

// Vault holds the private key that opens sealed secrets and the actions that
// may use them.
type Vault struct {
	// PrivateKey is an unprotected armored OpenPGP private key.
	PrivateKey string
	// SignerPublic, when set, requires every sealed message to be signed by that key.
	SignerPublic string
	// Actions maps an action name to the call it makes.
	Actions map[string]VaultAction
	// Client sends the request. Nil means netguard.SafeClient, which refuses
	// private and loopback addresses.
	Client *http.Client
}

// Validate checks the vault configuration.
func (v *Vault) Validate() error {
	if v.PrivateKey == "" {
		return errors.New("vault: private key is required")
	}
	if len(v.Actions) == 0 {
		return errors.New("vault: at least one action is required")
	}
	for name, a := range v.Actions {
		if !strings.HasPrefix(a.URL, "https://") {
			return fmt.Errorf("vault action %q: url must start with https://", name)
		}
		if a.Header == "" {
			return fmt.Errorf("vault action %q: header is required", name)
		}
		switch strings.ToUpper(a.Method) {
		case "", "GET", "POST", "HEAD":
		default:
			return fmt.Errorf("vault action %q: method must be GET, POST or HEAD", name)
		}
	}
	return nil
}

// WithVault adds a use_sealed_secret tool. The agent passes an armored OpenPGP
// message and an action name. The vault opens the message, makes the fixed call
// with the secret in the configured header, and returns the status and the
// response body with the secret removed. The agent never receives the secret.
//
// This keeps the secret out of the agent's context. It does not make the
// destination trustworthy, and a response that echoes the secret in an encoded
// form is not caught, so pick actions that call endpoints you control or trust.
func WithVault(v *Vault) Option {
	return func(c *config) { c.vault = v }
}

// VaultResult is what use_sealed_secret returns.
type VaultResult struct {
	Status   int    `json:"status"`
	Body     string `json:"body"`
	Redacted bool   `json:"redacted"`
	Signed   bool   `json:"signed"`
}

func addVaultTool(s *server.MCPServer, v *Vault) {
	names := make([]string, 0, len(v.Actions))
	for n := range v.Actions {
		names = append(names, n)
	}
	sort.Strings(names)
	s.AddTool(
		mcp.NewTool("use_sealed_secret",
			mcp.WithDescription("Use a sealed secret without seeing it. Pass an ASCII-armored OpenPGP message and the name of an allowed action. The vault opens the message, makes the action's fixed HTTPS call with the secret, and returns the HTTP status and body. You never receive the secret and cannot change where the call goes. Actions: "+strings.Join(names, ", ")),
			mcp.WithString("action", mcp.Required(), mcp.Description("Name of an allowed action.")),
			mcp.WithString("sealed", mcp.Required(), mcp.Description("The armored PGP message that holds the secret.")),
			mcp.WithOutputSchema[VaultResult](),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			res, err := v.use(ctx, req.GetString("action", ""), req.GetString("sealed", ""))
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultStructuredOnly(res), nil
		},
	)
}

func (v *Vault) use(ctx context.Context, action, sealed string) (VaultResult, error) {
	a, ok := v.Actions[action]
	if !ok {
		return VaultResult{}, errors.New("unknown action")
	}
	if sealed == "" {
		return VaultResult{}, errors.New("sealed is required")
	}
	opened, err := pgpkit.Decrypt(v.PrivateKey, sealed, v.SignerPublic)
	if err != nil {
		return VaultResult{}, errors.New("could not open the sealed message")
	}
	secret := strings.TrimRight(opened.Plaintext, "\r\n")
	if secret == "" {
		return VaultResult{}, errors.New("sealed message is empty")
	}
	method := strings.ToUpper(a.Method)
	if method == "" {
		method = http.MethodGet
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, a.URL, nil)
	if err != nil {
		return VaultResult{}, errors.New("action url is invalid")
	}
	req.Header.Set(a.Header, a.Prefix+secret)
	client := v.Client
	if client == nil {
		client = netguard.SafeClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		// The error text can quote the request, so never return it as is.
		return VaultResult{}, errors.New("the call failed")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxVaultBody))
	if err != nil {
		return VaultResult{}, errors.New("could not read the response")
	}
	body := string(b)
	red := strings.Contains(body, secret)
	if red {
		body = strings.ReplaceAll(body, secret, "[redacted]")
	}
	return VaultResult{Status: resp.StatusCode, Body: body, Redacted: red, Signed: opened.Signed}, nil
}
