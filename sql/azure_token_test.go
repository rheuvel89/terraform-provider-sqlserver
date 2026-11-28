package sql

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
)

type fakeCredential struct {
	calls  int
	scopes []string
	ctx    context.Context
	token  string
	err    error
}

func (f *fakeCredential) GetToken(ctx context.Context, opts policy.TokenRequestOptions) (azcore.AccessToken, error) {
	f.calls++
	f.scopes = opts.Scopes
	f.ctx = ctx
	if f.err != nil {
		return azcore.AccessToken{}, f.err
	}
	return azcore.AccessToken{Token: f.token, ExpiresOn: time.Now().Add(time.Hour)}, nil
}

// connectorWithCredential returns a Connector whose AzureLogin already holds
// cred, so tokenProvider uses it instead of building a real credential.
func connectorWithCredential(cred azcore.TokenCredential) *Connector {
	login := &AzureLogin{TenantID: "tenant", ClientID: "client", ClientSecret: "secret"}
	login.credentialOnce.Do(func() { login.credential = cred })
	return &Connector{AzureLogin: login}
}

type ctxKey struct{}

func TestTokenProvider_RequestsAzureSQLScope(t *testing.T) {
	cred := &fakeCredential{token: "token-123"}
	c := connectorWithCredential(cred)

	ctx := context.WithValue(context.Background(), ctxKey{}, "marker")
	token, err := c.tokenProvider(ctx)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "token-123" {
		t.Errorf("token = %q, want %q", token, "token-123")
	}
	if c.Token != "token-123" {
		t.Errorf("Connector.Token = %q, want %q", c.Token, "token-123")
	}
	if len(cred.scopes) != 1 || cred.scopes[0] != "https://database.windows.net/.default" {
		t.Errorf("scopes = %v, want [https://database.windows.net/.default]", cred.scopes)
	}
	if cred.ctx.Value(ctxKey{}) != "marker" {
		t.Error("tokenProvider did not pass the caller's context to GetToken")
	}
}

func TestTokenProvider_ReusesCredential(t *testing.T) {
	cred := &fakeCredential{token: "t"}
	c := connectorWithCredential(cred)

	for i := 0; i < 3; i++ {
		if _, err := c.tokenProvider(context.Background()); err != nil {
			t.Fatalf("call %d: unexpected error: %v", i, err)
		}
	}
	if cred.calls != 3 {
		t.Errorf("GetToken calls = %d, want 3 on the same credential", cred.calls)
	}
}

// connectLoop stops retrying on errors containing "error retrieving access
// token", so token failures must keep that text.
func TestTokenProvider_WrapsGetTokenError(t *testing.T) {
	c := connectorWithCredential(&fakeCredential{err: errors.New("AADSTS7000215: invalid client secret")})

	_, err := c.tokenProvider(context.Background())
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "error retrieving access token") || !strings.Contains(err.Error(), "AADSTS7000215") {
		t.Errorf("error = %q, want it to mention 'error retrieving access token' and the cause", err)
	}
}

func TestTokenProvider_InvalidTenantID(t *testing.T) {
	c := &Connector{AzureLogin: &AzureLogin{TenantID: "not a tenant!", ClientID: "client", ClientSecret: "secret"}}

	_, err := c.tokenProvider(context.Background())
	if err == nil {
		t.Fatal("expected an error for an invalid tenant ID")
	}
	if !strings.Contains(err.Error(), "error retrieving access token") {
		t.Errorf("error = %q, want it to mention 'error retrieving access token'", err)
	}
}

func TestConnector_AzureLoginUsesTokenProvider(t *testing.T) {
	c := connectorWithCredential(&fakeCredential{token: "t"})
	c.Host, c.Port = "localhost", "1433"

	conn, err := c.connector()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if conn == nil {
		t.Fatal("expected a connector")
	}
}
