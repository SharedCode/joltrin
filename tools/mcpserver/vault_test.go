package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"

	"github.com/sharedcode/joltrin/v5/pgpkit"
	"github.com/sharedcode/joltrin/v5/tools/runbookstore"
)

// fake, only used in tests
const vaultFixtureSecret = "jltn-vault-fixture-" + "41c7e9d2" + "08ab36f5"

func vaultFixture(t *testing.T, signer string) (c *client.Client, vault pgpkit.Key, seal func(string, string) string, calls *[]string) {
	t.Helper()
	var seen []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("Authorization"))
		if r.URL.Path == "/echo" {
			w.Write([]byte("you sent " + strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(srv.Close)
	vault, err := pgpkit.GenerateKey("vault", "", "")
	if err != nil {
		t.Fatal(err)
	}
	v := &Vault{
		PrivateKey:   vault.Private,
		SignerPublic: signer,
		Client:       srv.Client(),
		Actions: map[string]VaultAction{
			"ping": {URL: srv.URL + "/ping", Header: "Authorization", Prefix: "Bearer "},
			"echo": {URL: srv.URL + "/echo", Header: "Authorization", Prefix: "Bearer "},
		},
	}
	if err := v.Validate(); err != nil {
		t.Fatal(err)
	}
	c, err = client.NewInProcessClient(New(runbookstore.New(), WithVault(v)))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Initialize(ctx, mcp.InitializeRequest{Params: mcp.InitializeParams{
		ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
		ClientInfo:      mcp.Implementation{Name: "t", Version: "0"},
	}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	seal = func(secret, signerPrivate string) string {
		m, err := pgpkit.Encrypt(vault.Public, secret, signerPrivate)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	return c, vault, seal, &seen
}

func Test_MCP_UseSealedSecret_OnlyWithOption(t *testing.T) {
	if toolNames(t, taintClient(t, false))["use_sealed_secret"] {
		t.Fatal("use_sealed_secret must not exist without WithVault")
	}
	c, _, _, _ := vaultFixture(t, "")
	if !toolNames(t, c)["use_sealed_secret"] {
		t.Fatal("use_sealed_secret missing with WithVault")
	}
}

func Test_MCP_UseSealedSecret_UsesSecretWithoutReturningIt(t *testing.T) {
	c, _, seal, calls := vaultFixture(t, "")
	res := callTool(t, c, "use_sealed_secret", map[string]any{"action": "ping", "sealed": seal(vaultFixtureSecret+"\n", "")})
	if res.IsError {
		t.Fatalf("error: %s", resultText(res))
	}
	r := structuredAs[VaultResult](t, res)
	if r.Status != 200 || r.Body != `{"ok":true}` || r.Redacted {
		t.Fatalf("%+v", r)
	}
	if len(*calls) != 1 || (*calls)[0] != "Bearer "+vaultFixtureSecret {
		t.Fatalf("the endpoint did not receive the secret: %v", *calls)
	}
	if text := resultText(res) + string(res.RawStructuredContent); strings.Contains(text, vaultFixtureSecret) {
		t.Fatal("result contains the secret")
	}
}

func Test_MCP_UseSealedSecret_RedactsAnEchoedSecret(t *testing.T) {
	c, _, seal, _ := vaultFixture(t, "")
	res := callTool(t, c, "use_sealed_secret", map[string]any{"action": "echo", "sealed": seal(vaultFixtureSecret, "")})
	r := structuredAs[VaultResult](t, res)
	if !r.Redacted || strings.Contains(r.Body, vaultFixtureSecret) || !strings.Contains(r.Body, "[redacted]") {
		t.Fatalf("%+v", r)
	}
}

func Test_MCP_UseSealedSecret_Refusals(t *testing.T) {
	other, err := pgpkit.GenerateKey("other", "", "")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := pgpkit.GenerateKey("owner", "", "")
	if err != nil {
		t.Fatal(err)
	}
	c, vault, _, calls := vaultFixture(t, owner.Public)
	toOther, _ := pgpkit.Encrypt(other.Public, vaultFixtureSecret, owner.Private)
	unsigned, _ := pgpkit.Encrypt(vault.Public, vaultFixtureSecret, "")
	forged, _ := pgpkit.Encrypt(vault.Public, vaultFixtureSecret, other.Private)
	signed, _ := pgpkit.Encrypt(vault.Public, vaultFixtureSecret, owner.Private)
	cases := []struct {
		name string
		args map[string]any
	}{
		{"unknown action", map[string]any{"action": "drop", "sealed": signed}},
		{"not sealed to the vault", map[string]any{"action": "ping", "sealed": toOther}},
		{"unsigned when a signer is required", map[string]any{"action": "ping", "sealed": unsigned}},
		{"signed by someone else", map[string]any{"action": "ping", "sealed": forged}},
		{"garbage", map[string]any{"action": "ping", "sealed": "not a pgp message"}},
		{"empty", map[string]any{"action": "ping", "sealed": ""}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := callTool(t, c, "use_sealed_secret", tc.args)
			if !res.IsError {
				t.Fatalf("expected an error result: %s", resultText(res))
			}
			if strings.Contains(resultText(res), vaultFixtureSecret) {
				t.Fatal("error contains the secret")
			}
		})
	}
	if len(*calls) != 0 {
		t.Fatalf("a refused request still reached the endpoint: %v", *calls)
	}
	ok := callTool(t, c, "use_sealed_secret", map[string]any{"action": "ping", "sealed": signed})
	if ok.IsError || !structuredAs[VaultResult](t, ok).Signed {
		t.Fatalf("a correctly signed message should work: %s", resultText(ok))
	}
}

func Test_Vault_Validate(t *testing.T) {
	good := map[string]VaultAction{"a": {URL: "https://api.example/x", Header: "Authorization"}}
	for name, v := range map[string]*Vault{
		"no key":     {Actions: good},
		"no actions": {PrivateKey: "k"},
		"http url":   {PrivateKey: "k", Actions: map[string]VaultAction{"a": {URL: "http://api.example", Header: "X"}}},
		"no header":  {PrivateKey: "k", Actions: map[string]VaultAction{"a": {URL: "https://api.example"}}},
		"bad method": {PrivateKey: "k", Actions: map[string]VaultAction{"a": {URL: "https://api.example", Header: "X", Method: "DELETE"}}},
	} {
		if v.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := (&Vault{PrivateKey: "k", Actions: good}).Validate(); err != nil {
		t.Fatal(err)
	}
}
