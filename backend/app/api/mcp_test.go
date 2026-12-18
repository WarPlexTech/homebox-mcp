package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

type mcpBearer string

func (b mcpBearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	r.Header.Set("X-Tenant", uuid.NewString()) // must never select MCP tenant
	return http.DefaultTransport.RoundTrip(r)
}

func TestMCP(t *testing.T) {
	hasher.SetAPIKeyPepper([]byte("test-api-key-pepper"))
	ctx := t.Context()
	db, err := ent.Open("sqlite3", "file:"+t.TempDir()+"/test.db?_fk=1&_time_format=sqlite")
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, runMigrations(db, "sqlite3"))
	cfg := &config.Config{}
	cfg.Web.AppBase = "/house/"
	cfg.Web.MaxUploadSize = 4
	bus := eventbus.New()
	repos := repo.New(db, bus, config.Storage{ConnString: "file://" + t.TempDir(), PrefixPath: "/"}, "mem://{{ .Topic }}", config.Thumbnail{}, nil)
	svc := services.New(repos)
	a := &app{db: db, conf: cfg, repos: repos, services: svc, bus: bus}
	router := chi.NewRouter()
	router.Use(mid.Logger(zerolog.Nop()), mid.SecurityHeaders())
	a.mountRoutes(router, errchain.New(mid.Errors(zerolog.Nop())), repos)
	server := httptest.NewServer(router)
	defer server.Close()
	base := server.URL + "/house/api/v1"
	manage := "/users/self/mcp"
	request := func(method, path, bearer, body string, want int) string {
		req, err := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+bearer)
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Client().Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, want, resp.StatusCode, string(data))
		return string(data)
	}
	account := func(name string) (string, uuid.UUID) {
		group, err := repos.Groups.GroupCreate(ctx, name, uuid.Nil)
		require.NoError(t, err)
		hash, err := hasher.HashPassword("correct horse battery staple")
		require.NoError(t, err)
		user, err := repos.Users.Create(ctx, repo.UserCreate{Name: name, Email: name + "@example.com", Password: &hash, DefaultGroupID: group.ID})
		require.NoError(t, err)
		login, err := svc.User.Login(ctx, user.Email, "correct horse battery staple", false)
		require.NoError(t, err)
		return login.Raw, group.ID
	}
	session, gid := account("owner")
	request("POST", "/mcp", session, "{}", 401)
	request("POST", manage, session, `{"name":"test"}`, 409)
	request("PUT", manage, session, `{"enabled":true}`, 200)
	request("POST", manage, session, `{"name":"expired","expires":1}`, 400)
	request("POST", manage, session, `{"name":"bad","permissions":32}`, 400)
	issue := func(session, body string) string {
		var key struct{ Token string }
		require.NoError(t, json.Unmarshal([]byte(request("POST", manage, session, body, 200)), &key))
		require.NotEmpty(t, key.Token)
		return key.Token
	}
	key := issue(session, `{"name":"editor","permissions":31}`)
	reader := issue(session, `{"name":"reader"}`)
	request("GET", manage, key, "", 401)
	connect := func(key string) *mcp.ClientSession {
		client := mcp.NewClient(&mcp.Implementation{Name: "homebox-test", Version: "1"}, nil)
		cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: base + "/mcp", HTTPClient: &http.Client{Transport: mcpBearer(key), Timeout: 20 * time.Second}}, nil)
		require.NoError(t, err)
		t.Cleanup(func() { _ = cs.Close() })
		return cs
	}
	origin, err := http.NewRequestWithContext(ctx, "POST", base+"/mcp", nil)
	require.NoError(t, err)
	origin.Header.Set("Authorization", "Bearer "+key)
	origin.Header.Set("Origin", "https://untrusted.invalid")
	rejected, err := server.Client().Do(origin)
	require.NoError(t, err)
	rejected.Body.Close()
	require.Equal(t, 403, rejected.StatusCode)
	cs := connect(key)
	ro := connect(reader)
	tools, err := ro.ListTools(ctx, nil)
	require.NoError(t, err)
	require.Len(t, tools.Tools, 6)
	_, err = ro.CallTool(ctx, &mcp.CallToolParams{Name: "create_item", Arguments: map[string]string{"name": "blocked"}})
	require.Error(t, err)
	type args = map[string]any
	invoke := func(client *mcp.ClientSession, name string, in args, fail bool) *mcp.CallToolResult {
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: in})
		require.NoError(t, err)
		require.Equal(t, fail, result.IsError, "%s: %v", name, result.Content[0])
		return result
	}
	call := func(name string, in args) string {
		return invoke(cs, name, in, false).Content[0].(*mcp.TextContent).Text
	}
	var garage repo.EntityOut
	require.NoError(t, json.Unmarshal([]byte(call("create_location", args{"name": "Garage"})), &garage))
	call("create_location", args{"name": "Drawer", "parent": "Garage"})
	call("create_location", args{"name": "Drawer"})
	invoke(cs, "get_entity", args{"target": "Drawer"}, true)
	invoke(cs, "delete_record", args{"kind": "location", "id": garage.ID, "confirm": garage.ID}, true)
	invoke(cs, "update_entity", args{"target": "Garage", "parent": "Garage/Drawer"}, true)
	call("save_tag", args{"name": "Electrical"})
	call("save_type", args{"name": "Equipment"})
	call("create_item", args{"name": "Charger", "parent": "Garage/Drawer", "tags": []string{"Electrical"}, "category": "Equipment"})
	call("update_entity", args{"target": "Charger", "purchaseDate": "2026-02-01", "purchasePrice": 15.5, "quantity": 2, "warrantyExpires": "2027-02-01", "fields": []args{{"name": "Voltage", "type": "number", "numberValue": 12}}})
	summary := call("search_inventory", args{"within": "Garage", "tag": "Electrical", "warrantyFrom": "2027-01-01", "warrantyTo": "2027-03-01"})
	require.Contains(t, summary, "Garage / Drawer / Charger")
	require.Contains(t, summary, `"purchaseValue":31`)
	require.Contains(t, call("inventory_statistics", args{}), `"totalItemPrice":31`)
	call("save_maintenance", args{"item": "Charger", "name": "Check", "scheduledDate": "2026-03-01"})
	require.Contains(t, call("list_maintenance", args{"item": "Charger"}), "Check")
	defaultName, defaultQuantity := "Fuse", 2.0
	_, err = repos.EntityTemplates.Create(ctx, gid, repo.EntityTemplateCreate{Name: "Part", DefaultName: &defaultName, DefaultQuantity: &defaultQuantity})
	require.NoError(t, err)
	call("create_from_template", args{"template": "Part", "parent": "Garage"})
	require.Contains(t, call("get_entity", args{"target": "Fuse"}), "Garage / Fuse")
	var copyResult struct{ ID string }
	require.NoError(t, json.Unmarshal([]byte(call("duplicate_item", args{"target": "Fuse"})), &copyResult))
	require.NotEmpty(t, copyResult.ID)
	call("update_entity", args{"target": copyResult.ID, "name": "Fuse"})
	require.Contains(t, call("search_inventory", args{"duplicates": true}), `"matches":2`)
	invoke(cs, "delete_record", args{"kind": "item", "id": copyResult.ID, "confirm": "yes"}, true)
	call("delete_record", args{"kind": "item", "id": copyResult.ID, "confirm": copyResult.ID})
	require.Contains(t, call("list_categories", args{}), "Electrical")
	var photoID string
	var photo bytes.Buffer
	require.NoError(t, png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 64, 64))))
	for _, file := range []struct {
		name, kind string
		data       []byte
	}{{"original.png", "photo", photo.Bytes()}, {"invoice.pdf", "receipt", []byte("%PDF-1.4\n%%EOF")},
		// Base64 exceeds the SDK default request limit of 4 MiB.
		{"large.txt", "manual", bytes.Repeat([]byte("x"), 4<<20)}} {
		raw := call("upload_attachment", args{"target": "Charger", "filename": file.name, "type": file.kind, "data": base64.StdEncoding.EncodeToString(file.data)})
		var uploaded struct{ Attachments []repo.ItemAttachment }
		require.NoError(t, json.Unmarshal([]byte(raw), &uploaded))
		var id string
		for _, att := range uploaded.Attachments {
			if att.Title == file.name {
				id = att.ID.String()
			}
		}
		require.NotEmpty(t, id)
		content := invoke(ro, "download_attachment", args{"id": id}, false).Content[0]
		if file.kind == "photo" {
			require.Equal(t, file.data, content.(*mcp.ImageContent).Data)
			photoID = id
			call("update_attachment", args{"id": id, "title": "renamed.png", "primary": true})
			require.Contains(t, call("get_entity", args{"target": "Charger"}), "renamed.png")
		} else {
			require.Equal(t, file.data, content.(*mcp.EmbeddedResource).Resource.Blob)
		}
	}
	invoke(cs, "upload_attachment", args{"target": "Charger", "filename": "bad.png", "data": "invalid"}, true)
	call("create_item", args{"name": "Cable", "parent": "Charger"})
	call("move_items", args{"items": []string{"Cable", "Charger"}, "destination": "Garage"})
	require.Contains(t, call("get_entity", args{"target": "Cable"}), "Garage / Charger / Cable")
	require.Contains(t, call("get_entity", args{"target": "Charger"}), "Voltage")
	other, _ := account("other")
	request("PUT", manage, other, `{"enabled":true}`, 200)
	foreign := connect(issue(other, `{"name":"foreign","permissions":31}`))
	invoke(foreign, "get_entity", args{"target": "Charger"}, true)
	invoke(foreign, "download_attachment", args{"id": photoID}, true)
	invoke(foreign, "delete_record", args{"kind": "attachment", "id": photoID, "confirm": photoID}, true)
	invoke(ro, "download_attachment", args{"id": photoID}, false)
	list := request("GET", manage, session, "", 200)
	require.NotContains(t, list, key)
	var grants struct {
		Tokens []struct {
			Name, ID string
			Used     int64
		}
	}
	require.NoError(t, json.Unmarshal([]byte(list), &grants))
	require.Len(t, grants.Tokens, 2)
	for _, grant := range grants.Tokens {
		require.Positive(t, grant.Used)
		if grant.Name == "reader" {
			request("DELETE", manage+"/"+grant.ID, other, "", 200)
			invoke(ro, "get_entity", args{"target": "Charger"}, false)
			request("DELETE", manage+"/"+grant.ID, session, "", 200)
			request("POST", "/mcp", reader, "{}", 401)
		}
	}
	request("PUT", manage, session, `{"enabled":false}`, 200)
	request("POST", "/mcp", key, "{}", 401)
	request("PUT", manage, session, `{"enabled":true}`, 200)
	restricted := connect(issue(session, `{"name":"items","permissions":1}`))
	invoke(restricted, "update_entity", args{"target": "Garage", "name": "wrong"}, true)
	_, err = db.Sql().ExecContext(ctx, "UPDATE mcp_tokens SET expires_at=1 WHERE name='items'")
	require.NoError(t, err)
	_, err = restricted.ListTools(ctx, nil)
	require.Error(t, err)
	_, err = db.Sql().ExecContext(ctx, "DELETE FROM user_groups WHERE group_id=$1", gid)
	require.NoError(t, err)
	request("POST", "/mcp", key, "{}", 401)
}
