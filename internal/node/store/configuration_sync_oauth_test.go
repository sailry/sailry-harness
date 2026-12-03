package store

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/sailry/sailry-harness/internal/node/providers"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConfigurationMirrorProviderAccessRenewal(t *testing.T) {
	target, executor, desktop, remote := controllerCacheFixture(t)
	_, _, source := schemaFixture(t)
	ctx := t.Context()
	p := providerFixture()
	p.Api, p.Authentication = protocol.ConversationModelApiResponses, protocol.AuthenticationChatGptOAuth
	p.Endpoint = "https://chatgpt.com/backend-api/codex"
	p.Oauth = &protocol.ConversationOauthOptions{Kind: string(p.Authentication), Data: protocol.ConversationOauthOptionsChatGptOAuthPayload{UserAgent: "Fixture/1"}}
	id := protocol.NewCredentialID()
	p.Credential = &protocol.CredentialRef{Node: desktop, ID: id}
	p.Revision = 1
	info := pluginTestInfo("login-fixture", 'a')
	ext := protocol.DefaultPluginExtension()
	ext.Actions = []protocol.PluginAction{protocol.PluginActionAuthenticateModels, protocol.PluginActionInspectCredentials}
	ext.ApiVersion = "v1"
	auth := protocol.DefaultPluginModelAuthDeclaration()
	auth.ID, auth.Authentication, auth.Client.ClientID = "login", &p.Authentication, new("fixture-client")
	auth.Flow = protocol.PluginModelAuthFlow{Kind: "script", Data: protocol.PluginModelAuthFlowScriptPayload{Script: protocol.PluginModelAdapterScript{Entry: "auth.js", Resources: []string{}}, Handler: "step", Refresh: true, Requests: map[string]protocol.PluginModelAuthEndpoint{}}}
	ext.ModelAuth = []protocol.PluginModelAuthDeclaration{auth}
	info.Extension = &ext
	last := ""
	for index, access := range []string{"fixture-first", "fixture-renewed"} {
		var doc ConfigurationDocument
		if err := source.Node.Write(ctx, func(db *sql.Conn) error {
			if index == 0 {
				if _, err := InstallPlugin(ctx, db, info, 0, true); err != nil {
					return err
				}
			}
			capture, err := captureProviderLogin(ctx, db, p, protocol.NewRequestID())
			if err != nil {
				return err
			}
			grant := providers.AccountGrant{Kind: p.Authentication, Access: access, Refresh: "desktop-refresh-only", IDToken: "desktop-id-only", AccountID: new("fixture-account"), ExpiresAtMs: uint64(time.Now().Add(time.Hour).UnixMilli())}
			body, err := json.Marshal(grant)
			if err != nil {
				return err
			}
			key := protocol.NewSecret(string(body))
			if err = saveProviderConfiguration(ctx, db, providerConfiguration{ID: p.ID, Provider: &p, Listed: true, Authorizations: map[protocol.CredentialID]providerAuthorization{id: {Key: &key, Auth: &capture.Target, Authentication: p.Authentication, Revision: uint64(index + 1)}}}); err != nil {
				return err
			}
			if index == 0 {
				config := protocol.DefaultSessionConfig()
				config.Provider, config.Model, config.Credential = p.ID, p.DefaultModel, p.Credential
				config.Mode, config.Permission = protocol.WorkModeCode, protocol.PermissionAsk
				if _, err := SaveDefaults(ctx, db, desktop, protocol.Defaults{Config: &config}); err != nil {
					return err
				}
			}
			doc, err = ExportConfigurationSync(ctx, db, desktop)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(doc)
		if err != nil || bytes.Contains(body, []byte("desktop-refresh-only")) || bytes.Contains(body, []byte("desktop-id-only")) {
			t.Fatal("sync included a controller-only field", err)
		}
		fp, _, err := doc.SyncFingerprints()
		if err != nil || fp == last {
			t.Fatal("credential renewal did not change fingerprint", err)
		}
		last = fp
		if err = target.Node.Write(remote, func(db *sql.Conn) error {
			if index == 0 {
				if _, err := InstallPlugin(remote, db, info, 0, true); err != nil {
					return err
				}
				if err := PairLinkPeer(remote, db, desktop, "controller"); err != nil {
					return err
				}
				user, _ := UserFromContext(remote)
				if _, err := db.ExecContext(remote, "INSERT INTO configuration_sync_peers(peer,side,user) VALUES (?,'source',?)", desktop[:], user.ID.String()); err != nil {
					return err
				}
			}
			if _, err := ApplyConfigurationSync(remote, db, executor, doc, ConfigurationTargets{}); err != nil {
				return err
			}
			local, err := currentProvider(remote, db, p.ID, nil)
			if err != nil {
				return err
			}
			defaults, err := ReadDefaults(remote, db)
			if err != nil {
				return err
			}
			if defaults.Config == nil || defaults.Config.Credential == nil || local.Provider.Credential == nil || *defaults.Config.Credential != *local.Provider.Credential {
				t.Error("default model lost the executor's OAuth credential")
			}
			if ref := local.Provider.Credential; ref == nil || ref.ID != id || ref.Node != executor {
				t.Fatal("missing executor credential")
			}
			ref := *local.Provider.Credential
			key, err := ReadProviderAuthorization(remote, db, executor, *local.Provider, ref)
			if err != nil {
				return err
			}
			_, headers, err := providers.AccountHeaders(*local.Provider, key)
			if err != nil {
				return err
			}
			if headers.Get("Authorization") != "Bearer "+access || headers.Get("ChatGPT-Account-Id") != "fixture-account" {
				t.Fatal("model transport did not resolve the selected account")
			}
			renewal, err := BeginProviderRenewal(remote, db, executor, *local.Provider, ref, time.Now().Add(time.Hour))
			if renewal != nil {
				t.Fatal("executor started refresh")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := source.Node.Write(ctx, func(db *sql.Conn) error {
		saved, err := currentProvider(ctx, db, p.ID, nil)
		if err != nil {
			return err
		}
		saved.Authorizations[id].Auth.Fields["client_id"] = "different-client"
		if err := saveProviderConfiguration(ctx, db, *saved); err != nil {
			return err
		}
		doc, err := ExportConfigurationSync(ctx, db, desktop)
		if err == nil && (len(doc.Providers) != 1 || doc.Providers[0].Account != nil) {
			t.Fatal("an obsolete login binding supplied execution access")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

}
