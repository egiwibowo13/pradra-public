-- 0001_init.up.sql
-- AIForge core schema: multi-tenant identity, RBAC, API tokens, audit log.
--
-- Conventions (apply to all core + future business tables):
--   * UUID primary keys (default gen_random_uuid(), built-in PG >= 13)
--   * Audit columns: created_at, updated_at (timestamptz), updated_by (uuid, nullable)
--   * Soft delete via deleted_at (timestamptz, nullable); filter with WHERE deleted_at IS NULL
--   * Tenant scoping via organization_id and/or workspace_id
--   * ON DELETE RESTRICT for parents that must not be removed while children exist
--
-- Reference: docs/23-database-design.md

BEGIN;

-- ---------------------------------------------------------------------------
-- Shared trigger: keep updated_at in sync on UPDATE.
-- ---------------------------------------------------------------------------
CREATE OR REPLACE FUNCTION aiforge_set_updated_at()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    NEW.updated_at = now();
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------
-- users
-- ---------------------------------------------------------------------------
CREATE TABLE users (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email        text NOT NULL UNIQUE,
    display_name text NOT NULL DEFAULT '',
    type         text NOT NULL DEFAULT 'standard'
                 CHECK (type IN ('standard', 'service', 'admin')),
    status       text NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active', 'suspended', 'deactivated')),
    password_hash text,                       -- set by P-012 password login; nullable for service/SSO users
    last_login_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    updated_by   uuid,
    deleted_at   timestamptz
);

CREATE INDEX idx_users_status_active ON users (id) WHERE deleted_at IS NULL;
CREATE TRIGGER trg_users_updated_at
    BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- ---------------------------------------------------------------------------
-- organizations
-- ---------------------------------------------------------------------------
CREATE TABLE organizations (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL,
    slug       text NOT NULL UNIQUE,
    status     text NOT NULL DEFAULT 'active'
               CHECK (status IN ('provisioned', 'active', 'suspended', 'deleted')),
    owner_id   uuid REFERENCES users(id) ON DELETE SET NULL,
    config     jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid,
    deleted_at timestamptz
);

CREATE INDEX idx_organizations_owner ON organizations (owner_id);
CREATE TRIGGER trg_organizations_updated_at
    BEFORE UPDATE ON organizations
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- ---------------------------------------------------------------------------
-- roles
-- ---------------------------------------------------------------------------
CREATE TABLE roles (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name            text NOT NULL,
    scope           text NOT NULL
                    CHECK (scope IN ('platform', 'organization', 'workspace')),
    is_custom       boolean NOT NULL DEFAULT false,
    organization_id uuid REFERENCES organizations(id) ON DELETE CASCADE,
    description     text NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    updated_by      uuid,
    deleted_at      timestamptz,
    UNIQUE (scope, organization_id, name)
);

CREATE INDEX idx_roles_organization ON roles (organization_id) WHERE deleted_at IS NULL;
CREATE TRIGGER trg_roles_updated_at
    BEFORE UPDATE ON roles
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- ---------------------------------------------------------------------------
-- permissions
-- ---------------------------------------------------------------------------
CREATE TABLE permissions (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    action      text NOT NULL,          -- e.g. 'solution:create'
    resource    text NOT NULL,          -- e.g. 'solution'
    description text NOT NULL DEFAULT '',
    UNIQUE (action, resource)
);

-- ---------------------------------------------------------------------------
-- role_permissions
-- ---------------------------------------------------------------------------
CREATE TABLE role_permissions (
    role_id       uuid NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id uuid NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (role_id, permission_id)
);

CREATE INDEX idx_role_permissions_permission ON role_permissions (permission_id);

-- ---------------------------------------------------------------------------
-- workspaces
-- ---------------------------------------------------------------------------
CREATE TABLE workspaces (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    name            text NOT NULL,
    slug            text NOT NULL,
    status          text NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active', 'archived', 'deleted')),
    config          jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    updated_by      uuid,
    deleted_at      timestamptz,
    UNIQUE (organization_id, slug)
);

CREATE INDEX idx_workspaces_organization ON workspaces (organization_id) WHERE deleted_at IS NULL;
CREATE TRIGGER trg_workspaces_updated_at
    BEFORE UPDATE ON workspaces
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- ---------------------------------------------------------------------------
-- workspace_members
-- ---------------------------------------------------------------------------
CREATE TABLE workspace_members (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id     uuid REFERENCES roles(id) ON DELETE SET NULL,
    status      text NOT NULL DEFAULT 'active'
                CHECK (status IN ('active', 'suspended')),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    updated_by  uuid,
    UNIQUE (workspace_id, user_id)
);

CREATE INDEX idx_workspace_members_workspace ON workspace_members (workspace_id);
CREATE INDEX idx_workspace_members_user ON workspace_members (user_id);
CREATE TRIGGER trg_workspace_members_updated_at
    BEFORE UPDATE ON workspace_members
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- ---------------------------------------------------------------------------
-- user_roles (role assignments at platform / organization / workspace scope)
-- ---------------------------------------------------------------------------
CREATE TABLE user_roles (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id    uuid NOT NULL REFERENCES roles(id) ON DELETE RESTRICT,
    scope_type text NOT NULL
               CHECK (scope_type IN ('platform', 'organization', 'workspace')),
    scope_id   uuid,                     -- null for platform scope
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, role_id, scope_type, scope_id)
);

CREATE INDEX idx_user_roles_user ON user_roles (user_id);
CREATE INDEX idx_user_roles_scope ON user_roles (scope_type, scope_id);

-- ---------------------------------------------------------------------------
-- api_tokens
-- ---------------------------------------------------------------------------
-- Per docs/23 "Keep Secrets Out": store only the token hash and a non-secret
-- display prefix. The raw token is shown once at creation and never stored.
CREATE TABLE api_tokens (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name         text NOT NULL,
    token_hash   text NOT NULL UNIQUE,
    token_prefix text NOT NULL,          -- first chars for display/lookup
    status       text NOT NULL DEFAULT 'active'
                 CHECK (status IN ('active', 'revoked', 'expired')),
    last_used_at timestamptz,
    expires_at   timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    updated_by   uuid,
    revoked_at   timestamptz
);

CREATE INDEX idx_api_tokens_user ON api_tokens (user_id);
CREATE INDEX idx_api_tokens_prefix ON api_tokens (token_prefix);
CREATE TRIGGER trg_api_tokens_updated_at
    BEFORE UPDATE ON api_tokens
    FOR EACH ROW EXECUTE FUNCTION aiforge_set_updated_at();

-- ---------------------------------------------------------------------------
-- audit_logs (append-only; no updated_at, no UPDATE trigger)
-- ---------------------------------------------------------------------------
CREATE TABLE audit_logs (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id uuid REFERENCES organizations(id) ON DELETE SET NULL,
    actor_id      uuid REFERENCES users(id) ON DELETE SET NULL,
    action        text NOT NULL,
    resource_type text NOT NULL,
    resource_id   uuid,
    details       jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_audit_logs_org_time ON audit_logs (organization_id, created_at);
CREATE INDEX idx_audit_logs_resource ON audit_logs (resource_type, resource_id);

COMMIT;
