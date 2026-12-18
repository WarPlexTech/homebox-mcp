// Package mcpserver exposes a stateless, collection-bound inventory interface.
package mcpserver

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/pkgs/hasher"
)

const (
	inventory = 1 << iota
	organize
	files
	maintenance
	remove
	all = inventory | organize | files | maintenance | remove
)

type Server struct {
	DB       *sql.DB
	Repos    *repo.AllRepos
	Entities *services.EntityService
	MaxBytes int64
	handlers sync.Map
}
type token struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Permissions int       `json:"permissions"`
	Created     int64     `json:"created"`
	Expires     int64     `json:"expires"`
	Used        int64     `json:"used"`
}

func digest(key string) string { return fmt.Sprintf("%x", hasher.HashAPIKey(key)) }

// Manage is mounted only behind account middleware. A separate credential
// namespace prevents MCP secrets from ever authorizing REST calls.
func (s *Server) Manage(w http.ResponseWriter, r *http.Request) error {
	c := services.NewContext(r.Context())
	w.Header().Set("Cache-Control", "no-store")
	if services.IsAPIKeyAuth(c) || c.UID == uuid.Nil || c.GID == uuid.Nil {
		http.Error(w, "Session required", 403)
		return nil
	}
	if r.Method == "POST" || r.Method == "PUT" {
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			http.Error(w, "Expected JSON", http.StatusUnsupportedMediaType)
			return nil
		}
	}
	var result any
	var err error
	var id uuid.UUID
	switch r.Method {
	case "GET":
		var enabled bool
		err = s.DB.QueryRowContext(c, "SELECT enabled FROM mcp_settings WHERE user_id=$1 AND group_id=$2", c.UID, c.GID).Scan(&enabled)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		rows, e := s.DB.QueryContext(c, "SELECT id,name,permissions,created_at,expires_at,last_used_at FROM mcp_tokens WHERE user_id=$1 AND group_id=$2 ORDER BY created_at DESC", c.UID, c.GID)
		if e != nil {
			return e
		}
		defer rows.Close()
		list := []token{}
		for rows.Next() {
			var t token
			if e = rows.Scan(&t.ID, &t.Name, &t.Permissions, &t.Created, &t.Expires, &t.Used); e != nil {
				return e
			}
			list = append(list, t)
		}
		err = rows.Err()
		result = map[string]any{"enabled": enabled, "tokens": list, "groupId": c.GID}
	case "PUT":
		var body struct {
			Enabled *bool `json:"enabled"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil || body.Enabled == nil {
			http.Error(w, "Expected enabled boolean", 400)
			return nil
		}
		_, err = s.DB.ExecContext(c, `INSERT INTO mcp_settings(user_id,group_id,enabled) VALUES($1,$2,$3)
 ON CONFLICT(user_id,group_id) DO UPDATE SET enabled=excluded.enabled`, c.UID, c.GID, *body.Enabled)
		result = body
	case "POST":
		var t token
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&t) != nil || strings.TrimSpace(t.Name) == "" || len(t.Name) > 128 || t.Permissions & ^all != 0 || t.Permissions == remove || (t.Expires != 0 && t.Expires <= time.Now().Unix()) {
			http.Error(w, "Invalid name, permissions or expiration", 400)
			return nil
		}
		id = uuid.New()
		key := "hbmcp_" + rand.Text() + rand.Text()
		var res sql.Result
		res, err = s.DB.ExecContext(c, `INSERT INTO mcp_tokens(id,name,digest,permissions,created_at,expires_at,user_id,group_id)
 SELECT $1,$2,$3,$4,$5,$6,user_id,group_id FROM mcp_settings WHERE user_id=$7 AND group_id=$8 AND enabled`, id, strings.TrimSpace(t.Name), digest(key), t.Permissions, time.Now().Unix(), t.Expires, c.UID, c.GID)
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				http.Error(w, "Enable MCP first", 409)
				return nil
			}
		}
		result = map[string]string{"token": key}
	case "DELETE":
		id, err = uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			http.Error(w, "Invalid id", 400)
			return nil
		}
		_, err = s.DB.ExecContext(c, "DELETE FROM mcp_tokens WHERE id=$1 AND user_id=$2 AND group_id=$3", id, c.UID, c.GID)
		result = map[string]bool{"revoked": true}
	}
	if err != nil {
		return err
	}
	if r.Method != "GET" {
		log.Info().Str("method", r.Method).Str("token_id", id.String()).Str("user", c.UID.String()).Str("group", c.GID.String()).Msg("MCP access changed")
	}
	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(result)
}

type principal struct {
	UID, GID, ID uuid.UUID
	Permissions  int
}
type authKey struct{}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	// Native clients omit Origin. Refuse browser cross-origin and DNS rebinding requests.
	if len(r.Header.Values("Origin")) != 0 {
		http.Error(w, "Browser origins are not allowed", 403)
		return
	}
	scheme, key, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	var p principal
	if len(r.Header.Values("Authorization")) != 1 || !strings.EqualFold(scheme, "Bearer") || !strings.HasPrefix(key, "hbmcp_") || len(key) > 128 || !s.authenticate(r, key, &p) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="HomeBox MCP"`)
		http.Error(w, "Invalid or disabled MCP token", 401)
		return
	}

	handler, ok := s.handlers.Load(p.Permissions)
	if !ok {
		server := s.tools(p.Permissions)
		// The SDK defaults to 4 MiB. Allow the encoded file plus a bounded
		// JSON envelope, then enforce the original byte limit in upload.
		opts := &mcp.StreamableHTTPOptions{
			Stateless: true, JSONResponse: true,
			MaxRequestBodyBytes: 4*((s.MaxBytes+2)/3) + (1 << 20),
		}
		handler, _ = s.handlers.LoadOrStore(p.Permissions, mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, opts))
	}
	handler.(http.Handler).ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authKey{}, p)))
}

func (s *Server) authenticate(r *http.Request, key string, p *principal) bool {
	now := time.Now().Unix()
	err := s.DB.QueryRowContext(r.Context(), `UPDATE mcp_tokens SET last_used_at=$1
 WHERE digest=$2 AND (expires_at=0 OR expires_at>$3) AND EXISTS (
 SELECT 1 FROM mcp_settings s JOIN user_groups g USING(user_id,group_id)
 WHERE s.user_id=mcp_tokens.user_id AND s.group_id=mcp_tokens.group_id AND s.enabled)
 RETURNING user_id,group_id,id,permissions`, now, digest(key), now).Scan(&p.UID, &p.GID, &p.ID, &p.Permissions)
	if err != nil && err != sql.ErrNoRows {
		log.Error().Msg("MCP credential lookup failed")
	}
	return err == nil
}
