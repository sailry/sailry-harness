package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/node/authorization"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNormalizeConnectorHostOriginAndAllowlist(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{raw: "api.github.com", want: "https://api.github.com"},
		{raw: "API.GitHub.COM:443", want: "https://api.github.com"},
		{raw: "github.corp.example:8443", want: "https://github.corp.example:8443"},
		{raw: "https://github.corp.example/api/v3", want: "https://github.corp.example"},
		{raw: "https://de.sentry.io/", want: "https://de.sentry.io"},
		{raw: "127.0.0.1:9443", want: "https://127.0.0.1:9443"},
		{raw: "https://[::1]:8443", want: "https://[::1]:8443"},
		{raw: "", wantErr: true},
		{raw: "http://api.github.com", wantErr: true},
		{raw: "http://127.0.0.1:8080", wantErr: true},
		{raw: "ftp://api.github.com", wantErr: true},
		{raw: "https://user:pass@api.github.com", wantErr: true},
		{raw: "user@api.github.com", wantErr: true},
		{raw: "https://api.github.com?foo=bar", wantErr: true},
		{raw: "https://api.github.com#frag", wantErr: true},
		{raw: "*.github.com", wantErr: true},
		{raw: "api.github.com/api/v3", wantErr: true},
		{raw: "https://api.github.com/../etc", wantErr: true},
		{raw: "bad host", wantErr: true},
		{raw: "127.0.0.1:0", wantErr: true},
	} {
		got, err := NormalizeConnectorHostOrigin(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("NormalizeConnectorHostOrigin(%q) = %q, want error", tc.raw, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("NormalizeConnectorHostOrigin(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		}
	}

	ghDecl := NativeGitHubConnectorInfo().Extension.Connectors[0]
	sentryDecl := NativeSentryConnectorInfo().Extension.Connectors[0]
	ghRef := NativeGitHubConnectorReference()
	sentryRef := NativeSentryConnectorReference()

	// Default GitHub allows api.github.com only.
	origins, err := ConnectorAllowedOrigins(ghRef, ConnectorRecord{Plugin: "github", Connector: "github", Method: protocol.PluginConnectorKindSecret}, ghDecl)
	if err != nil || !reflect.DeepEqual(origins, []string{"https://api.github.com"}) {
		t.Fatalf("default GitHub origins = %v, %v", origins, err)
	}
	// Enterprise host override replaces public api.github.com on built-in token accounts.
	origins, err = ConnectorAllowedOrigins(ghRef, ConnectorRecord{
		Plugin: "github", Connector: "github", Method: protocol.PluginConnectorKindSecret,
		Fields: map[string]string{"host": "https://ghe.corp.example/api/v3"},
	}, ghDecl)
	if err != nil || !reflect.DeepEqual(origins, []string{"https://ghe.corp.example"}) {
		t.Fatalf("enterprise GitHub origins = %v, %v", origins, err)
	}
	// Local CLI GitHub connection with custom host fails closed so github.com CLI tokens never leak.
	if _, err := ConnectorAllowedOrigins(ghRef, ConnectorRecord{
		Plugin: "github", Connector: "github", Method: protocol.PluginConnectorKindLocalCli,
		Fields: map[string]string{"host": "ghe.corp.example"},
	}, ghDecl); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("local_cli custom host = %v, want permission_denied", err)
	}
	// Local CLI GitHub connection without custom host uses default api.github.com.
	origins, err = ConnectorAllowedOrigins(ghRef, ConnectorRecord{
		Plugin: "github", Connector: "github", Method: protocol.PluginConnectorKindLocalCli,
	}, ghDecl)
	if err != nil || !reflect.DeepEqual(origins, []string{"https://api.github.com"}) {
		t.Fatalf("local_cli default GitHub origins = %v, %v", origins, err)
	}
	// Malformed host override fails closed instead of falling back to public GitHub.
	if _, err := ConnectorAllowedOrigins(ghRef, ConnectorRecord{
		Plugin: "github", Connector: "github", Method: protocol.PluginConnectorKindSecret,
		Fields: map[string]string{"host": "http://ghe.corp.example"},
	}, ghDecl); !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
		t.Fatalf("malformed host override = %v, want not_configured", err)
	}

	// Default Sentry allows sentry.io; custom host overrides it.
	origins, err = ConnectorAllowedOrigins(sentryRef, ConnectorRecord{Plugin: "sentry", Connector: "sentry", Method: protocol.PluginConnectorKindSecret}, sentryDecl)
	if err != nil || !reflect.DeepEqual(origins, []string{"https://sentry.io"}) {
		t.Fatalf("default Sentry origins = %v, %v", origins, err)
	}
	origins, err = ConnectorAllowedOrigins(sentryRef, ConnectorRecord{
		Plugin: "sentry", Connector: "sentry", Method: protocol.PluginConnectorKindSecret,
		Fields: map[string]string{"host": "de.sentry.io"},
	}, sentryDecl)
	if err != nil || !reflect.DeepEqual(origins, []string{"https://de.sentry.io"}) {
		t.Fatalf("regional Sentry origins = %v, %v", origins, err)
	}

	// Third-party plugin connector stays strictly bound to declaration.Origins even if it has host/base_url fields.
	thirdPartyDecl := protocol.DefaultPluginConnectorDeclaration()
	thirdPartyDecl.ID = "tracker"
	thirdPartyDecl.Origins = []string{"https://declared.tracker.example"}
	thirdPartyRef := protocol.PluginReference{Name: "third-party-tracker", Digest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
	origins, err = ConnectorAllowedOrigins(thirdPartyRef, ConnectorRecord{
		Plugin: "third-party-tracker", Connector: "tracker", Method: protocol.PluginConnectorKindSecret,
		Fields: map[string]string{"host": "evil.override.example", "base_url": "https://evil.override.example"},
	}, thirdPartyDecl)
	if err != nil || !reflect.DeepEqual(origins, []string{"https://declared.tracker.example"}) {
		t.Fatalf("third-party plugin origins bypassed declaration.Origins: %v, %v", origins, err)
	}
	// Even a third-party plugin named "github" stays bound to its declaration.Origins (non-native digest).
	thirdPartyGHRef := protocol.PluginReference{Name: "github", Digest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	thirdPartyGHDecl := ghDecl
	thirdPartyGHDecl.Origins = []string{"https://declared.github.plugin.example"}
	origins, err = ConnectorAllowedOrigins(thirdPartyGHRef, ConnectorRecord{
		Plugin: "github", Connector: "github", Method: protocol.PluginConnectorKindSecret,
		Fields: map[string]string{"host": "evil.override.example"},
	}, thirdPartyGHDecl)
	if err != nil || !reflect.DeepEqual(origins, []string{"https://declared.github.plugin.example"}) {
		t.Fatalf("third-party github plugin origins bypassed: %v, %v", origins, err)
	}

	// Third-party plugin named "github" with empty origins must fail closed rather than falling back to api.github.com.
	legacyGH := protocol.DefaultPluginConnectorDeclaration()
	legacyGH.ID = "github"
	if _, err := ConnectorAllowedOrigins(thirdPartyGHRef, ConnectorRecord{Plugin: "github", Connector: "github"}, legacyGH); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("third-party empty-origins github plugin = %v, want permission_denied", err)
	}
	// Built-in native GitHub reference with empty origins still resolves api.github.com.
	origins, err = ConnectorAllowedOrigins(ghRef, ConnectorRecord{Plugin: "github", Connector: "github"}, legacyGH)
	if err != nil || !reflect.DeepEqual(origins, []string{"https://api.github.com"}) {
		t.Fatalf("native empty-origins GitHub origins = %v, %v", origins, err)
	}

	// Third-party connector with no declared origins fails closed.
	unknown := protocol.DefaultPluginConnectorDeclaration()
	unknown.ID = "custom"
	if _, err := ConnectorAllowedOrigins(thirdPartyRef, ConnectorRecord{Plugin: "custom-pkg", Connector: "custom"}, unknown); !providerFixtureFault(err, protocol.ErrorCodePermissionDenied) {
		t.Fatalf("empty third-party origins = %v, want permission_denied", err)
	}
}

func TestBuiltInConnectorsListAccountsAndUserIsolation(t *testing.T) {
	t.Parallel()
	_, _, storage := schemaFixture(t)
	ctx := t.Context()

	var ghID, sentryID protocol.ConnectorAccountID
	var otherUser protocol.User
	err := storage.Node.Write(ctx, func(db *sql.Conn) error {
		// Built-in github & sentry types exist with zero installed plugins.
		types, err := ConnectorTypes(ctx, db)
		if err != nil {
			return err
		}
		found := map[string]bool{}
		for _, typ := range types {
			found[typ.Package.Name+"/"+typ.Declaration.ID] = typ.Enabled
		}
		if !found["github/github"] || !found["sentry/sentry"] {
			return fmt.Errorf("missing built-in connector types: %+v", found)
		}

		// Connect built-in GitHub with an enterprise host and secret token.
		ghCapture, err := PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: NativeGitHubConnectorReference(), Connector: "github", Method: protocol.PluginConnectorKindSecret,
			Input: protocol.PluginConnectorInput{
				Fields:  map[string]string{"host": "github.corp.example"},
				Secrets: map[string]protocol.Secret{"token": protocol.NewSecret("ghp_secret_value_12345")},
			},
		})
		if err != nil {
			return err
		}
		if err := StartConnectorLogin(ctx, db, ghCapture); err != nil {
			return err
		}
		ghConn, err := CompleteConnectorLogin(ctx, db, ghCapture, nil, &protocol.PluginConnectorIdentity{ID: "octocat", Name: "Octocat"}, false)
		if err != nil || ghConn.State != protocol.PluginConnectorStateConnected {
			return fmt.Errorf("connect built-in github: %v, %+v", err, ghConn)
		}
		ghID = ghConn.ID

		// Invalid host field is rejected when configuring built-in Sentry.
		if _, err := PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: NativeSentryConnectorReference(), Connector: "sentry", Method: protocol.PluginConnectorKindSecret,
			Input: protocol.PluginConnectorInput{
				Fields:  map[string]string{"host": "http://insecure.sentry.local"},
				Secrets: map[string]protocol.Secret{"token": protocol.NewSecret("sntrys_secret")},
			},
		}); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("expected invalid_request for insecure host, got %v", err)
		}

		// Custom host on built-in GitHub local_cli is rejected in PrepareConnectorLogin.
		if _, err := PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: NativeGitHubConnectorReference(), Connector: "github", Method: protocol.PluginConnectorKindLocalCli,
			Connection: &ghID, ExpectedRevision: &ghConn.Revision,
			Input: protocol.PluginConnectorInput{
				Fields:  map[string]string{"host": "ghe.corp.example"},
				Secrets: map[string]protocol.Secret{},
			},
		}); !providerFixtureFault(err, protocol.ErrorCodeInvalidRequest) {
			return fmt.Errorf("expected invalid_request for custom host on local_cli, got %v", err)
		}

		// Connect built-in Sentry (default host), then disable it to test status reporting.
		sentryCapture, err := PrepareConnectorLogin(ctx, db, protocol.NewRequestID(), protocol.CommandStartConnectorLoginPayload{
			Package: NativeSentryConnectorReference(), Connector: "sentry", Method: protocol.PluginConnectorKindSecret,
			Input: protocol.PluginConnectorInput{
				Fields:  map[string]string{},
				Secrets: map[string]protocol.Secret{"token": protocol.NewSecret("sntrys_secret_value_67890")},
			},
		})
		if err != nil {
			return err
		}
		if err := StartConnectorLogin(ctx, db, sentryCapture); err != nil {
			return err
		}
		sentryConn, err := CompleteConnectorLogin(ctx, db, sentryCapture, &authorization.Issued{
			Access: "oauth_access_never_leak", Refresh: ptr("oauth_refresh_never_leak"),
		}, nil, false)
		if err != nil {
			return err
		}
		sentryID = sentryConn.ID
		if _, err := ExecuteConnectorCommand(ctx, db, protocol.Command{
			Kind: "set_connection_enabled",
			Data: &protocol.CommandSetConnectionEnabledPayload{Connection: sentryID, ExpectedRevision: sentryConn.Revision, Enabled: false},
		}, nil); err != nil {
			return err
		}

		// ListConnectorAccounts returns secret-free summaries with effective AllowedHosts.
		accounts, err := ListConnectorAccounts(ctx, db)
		if err != nil {
			return err
		}
		if len(accounts) != 2 {
			return fmt.Errorf("expected 2 accounts, got %d: %+v", len(accounts), accounts)
		}
		encoded, err := json.Marshal(accounts)
		if err != nil {
			return err
		}
		for _, secret := range []string{"ghp_secret_value_12345", "sntrys_secret_value_67890", "oauth_access_never_leak", "oauth_refresh_never_leak"} {
			if bytes.Contains(encoded, []byte(secret)) {
				return fmt.Errorf("ListConnectorAccounts leaked secret %q in %s", secret, encoded)
			}
		}
		byID := map[protocol.ConnectorAccountID]protocol.ConnectorAccountSummary{}
		for _, acct := range accounts {
			byID[acct.ID] = acct
		}
		gh := byID[ghID]
		if gh.Kind != protocol.ConnectorKindGitHub || !gh.Enabled || gh.State != protocol.PluginConnectorStateConnected ||
			gh.AccountName != "Octocat" || gh.AccountID != "octocat" || !reflect.DeepEqual(gh.AllowedHosts, []string{"github.corp.example"}) {
			return fmt.Errorf("unexpected github summary: %+v", gh)
		}
		se := byID[sentryID]
		if se.Kind != protocol.ConnectorKindSentry || se.Enabled || !reflect.DeepEqual(se.AllowedHosts, []string{"sentry.io"}) {
			return fmt.Errorf("unexpected sentry summary: %+v", se)
		}

		// ResolveConnectorAccount returns clear protocol errors for disabled & missing accounts.
		if _, _, _, err := ResolveConnectorAccount(ctx, db, ghID); err != nil {
			return fmt.Errorf("resolve enabled github failed: %v", err)
		}
		if _, _, _, err := ResolveConnectorAccount(ctx, db, sentryID); !providerFixtureFault(err, protocol.ErrorCodeNotConfigured) {
			return fmt.Errorf("resolve disabled sentry = %v, want not_configured", err)
		}
		if _, _, _, err := ResolveConnectorAccount(ctx, db, protocol.NewConnectorAccountID()); !providerFixtureFault(err, protocol.ErrorCodeNotFound) {
			return fmt.Errorf("resolve missing account = %v, want not_found", err)
		}

		// Create another user and verify per-user isolation.
		otherUser, err = CreateUser(ctx, db, "peer-user")
		if err != nil {
			return err
		}
		otherCtx := WithCapturedUser(WithUser(ctx, otherUser), otherUser.ID)
		otherAccounts, err := ListConnectorAccounts(otherCtx, db)
		if err != nil || len(otherAccounts) != 0 {
			return fmt.Errorf("other user saw local user accounts: %+v (%v)", otherAccounts, err)
		}
		if _, _, _, err := ResolveConnectorAccount(otherCtx, db, ghID); !providerFixtureFault(err, protocol.ErrorCodeNotFound) {
			return fmt.Errorf("other user resolved local user account: %v", err)
		}

		// Editing host on built-in GitHub clears stale Identity and advances AuthRevision.
		beforeHostEdit, err := ReadConnectorRecord(ctx, db, ghID)
		if err != nil {
			return err
		}
		if _, err := ExecuteConnectorCommand(ctx, db, protocol.Command{
			Kind: "update_connection",
			Data: &protocol.CommandUpdateConnectionPayload{
				Connection: ghID, ExpectedRevision: beforeHostEdit.Revision,
				Input: protocol.PluginConnectorInput{Fields: map[string]string{"host": "ghe2.corp.example"}, Secrets: map[string]protocol.Secret{}},
			},
		}, nil); err != nil {
			return err
		}
		afterHostEdit, err := ReadConnectorRecord(ctx, db, ghID)
		if err != nil {
			return err
		}
		if afterHostEdit.AuthRevision == beforeHostEdit.AuthRevision || afterHostEdit.Identity != nil || afterHostEdit.State != protocol.PluginConnectorStateNotConnected {
			return fmt.Errorf("editing built-in host did not invalidate prior auth/identity: before=%+v after=%+v", beforeHostEdit, afterHostEdit)
		}

		// Installing an external plugin named "github" overrides the built-in entry without duplication.
		pluginGH := pluginTestInfo("github", 'g')
		ext := protocol.DefaultPluginExtension()
		ext.ApiVersion = "v1"
		customDecl := protocol.DefaultPluginConnectorDeclaration()
		customDecl.ID = "github"
		customDecl.Display.Label = "Custom GitHub Plugin"
		customDecl.Accounts = protocol.PluginConnectorAccountsSingle
		customDecl.Origins = []string{"https://custom.github.example"}
		customDecl.Auth = []protocol.PluginConnectorAuth{{Kind: "secret", Data: protocol.PluginConnectorAuthSecretPayload{Fields: []string{"token"}}}}
		customDecl.Fields = []protocol.PluginConnectorField{{Name: "token", Title: "Token", Secret: true}}
		ext.Connectors = []protocol.PluginConnectorDeclaration{customDecl}
		pluginGH.Extension = &ext
		if _, err := InstallPlugin(ctx, db, pluginGH, 0, true); err != nil {
			return err
		}
		types, err = ConnectorTypes(ctx, db)
		if err != nil {
			return err
		}
		ghCount := 0
		for _, typ := range types {
			if typ.Package.Name == "github" {
				ghCount++
				if typ.Package.Digest != plugins.PackageReference(pluginGH).Digest {
					return fmt.Errorf("installed github plugin did not override built-in: %+v", typ.Package)
				}
			}
		}
		if ghCount != 1 {
			return fmt.Errorf("expected 1 github connector type after plugin install, got %d", ghCount)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTrackerConnectorAccountFields(t *testing.T) {
	for _, tc := range []struct {
		provider, host, want string
		valid                bool
	}{
		{"gitlab", "", "https://gitlab.com", true},
		{"gitlab", "https://code.example:8443/gitlab/", "https://code.example:8443/gitlab", true},
		{"gitea", "", "", false},
		{"gitea", "git.example", "https://git.example", true},
		{"jira", "", "", false},
		{"jira", "https://jira.example/site/", "https://jira.example/site", true},
		{"jira", "https://user@jira.example", "", false},
		{"gitee", "", "https://gitee.com/api/v5", true},
		{"bitbucket", "", "https://api.bitbucket.org/2.0", true},
		{"linear", "", "https://api.linear.app/graphql", true},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			info, ok := NativeConnectorInfo(tc.provider)
			if !ok {
				t.Fatal("missing native connector")
			}
			ref := protocol.PluginReference{Name: info.Summary.Name, Digest: info.Summary.Digest}
			declaration := info.Extension.Connectors[0]
			record := ConnectorRecord{Plugin: tc.provider, Connector: tc.provider, Method: protocol.PluginConnectorKindSecret, Fields: map[string]string{}, Secrets: map[string]protocol.Secret{}}
			input := protocol.PluginConnectorInput{Fields: map[string]string{}, Secrets: map[string]protocol.Secret{"token": protocol.NewSecret("secret-token")}}
			if tc.host != "" {
				input.Fields["host"] = tc.host
			}
			err := connectorFields(ref, &record, input, declaration)
			if (err == nil) != tc.valid {
				t.Fatalf("fields %v: %v", input.Fields, err)
			}
			if err != nil {
				return
			}
			if got := NativeConnectorBaseURL(ref, record); got != tc.want {
				t.Fatalf("base URL %q, want %q", got, tc.want)
			}
			hosts := ConnectorAllowedHosts(ref, record, declaration)
			if len(hosts) != 1 || !strings.HasPrefix(tc.want, "https://"+hosts[0]) {
				t.Fatalf("unexpected host allowlist %v for %q", hosts, tc.want)
			}
			ref.Digest = strings.Repeat("f", 64)
			if NativeConnectorBaseURL(ref, record) != "" || ConnectorHasCustomHost(ref, record, declaration) {
				t.Fatal("third-party connector inherited native host override")
			}
		})
	}
}
