-- +goose Up
CREATE TABLE mcp_settings (
    user_id uuid NOT NULL,
    group_id uuid NOT NULL,
    enabled boolean NOT NULL DEFAULT false,
    PRIMARY KEY (user_id, group_id),
    FOREIGN KEY (user_id, group_id) REFERENCES user_groups(user_id, group_id) ON DELETE CASCADE
);

CREATE TABLE mcp_tokens (
    id uuid PRIMARY KEY NOT NULL,
    user_id uuid NOT NULL,
    group_id uuid NOT NULL,
    name text NOT NULL,
    digest text NOT NULL UNIQUE,
    permissions integer NOT NULL,
    created_at bigint NOT NULL,
    expires_at bigint NOT NULL,
    last_used_at bigint NOT NULL DEFAULT 0,
    FOREIGN KEY (user_id, group_id) REFERENCES mcp_settings(user_id, group_id) ON DELETE CASCADE
);
CREATE INDEX mcp_tokens_owner ON mcp_tokens(user_id, group_id);

-- +goose Down
DROP TABLE mcp_tokens;
DROP TABLE mcp_settings;
