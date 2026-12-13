-- +goose Up
-- Teams v1 resource scope expansion (#890, docs/adr/0033-teams-v1.md,
-- docs/storage.md "Team scopes"). Additive side tables keyed by the stable
-- legacy IDs. Migration 0085 (a Go backfill) scopes every existing row.
--
-- Two kinds of composite foreign keys:
-- * coupling keys tie a copied parent link to the legacy row
--   (ON UPDATE CASCADE ON DELETE CASCADE), so legacy moves and merges keep
--   the scope row in step;
-- * matching keys tie scopes to each other (same team, visibility, owner),
--   DEFERRABLE INITIALLY DEFERRED so one transaction can change a tree and
--   its members together.

-- Legacy parent keys the coupling keys reference.
CREATE UNIQUE INDEX tasks_project_key ON tasks(id, project_id);
CREATE UNIQUE INDEX tasks_tree_key ON tasks(id, tree_id);
CREATE UNIQUE INDEX tasks_schedule_key ON tasks(id, schedule_id);
CREATE UNIQUE INDEX schedules_project_key ON schedules(id, project_id);
CREATE UNIQUE INDEX harness_connections_machine_key ON harness_connections(id, machine_id);
CREATE UNIQUE INDEX project_bindings_scope_key ON project_bindings(id, project_id, connection_id);
CREATE UNIQUE INDEX external_projects_group_key ON external_projects(connection_id, external_id, workspace, group_project_id);
CREATE UNIQUE INDEX external_projects_historical_key ON external_projects(connection_id, external_id, workspace, historical_project_id);
CREATE UNIQUE INDEX task_handoffs_source_key ON task_handoffs(id, task_id, source_task_id);

-- Projects: team-wide scope roots.
CREATE TABLE project_scopes (
 project_id INTEGER PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 UNIQUE (team_id, project_id)
);

-- Machine registrations: each machines.id is one registration of one team
-- with one owner. identity_key is the team-scoped worker installation
-- identity (#894); machines_fingerprint_idx stays the legacy global index.
CREATE TABLE machine_registrations (
 machine_id INTEGER PRIMARY KEY REFERENCES machines(id) ON DELETE CASCADE,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 owner_user_id INTEGER NOT NULL,
 identity_key TEXT NOT NULL DEFAULT '',
 origin TEXT NOT NULL CHECK (origin IN ('legacy', 'registered')),
 -- When the legacy team-wide grant was issued: at most once, so a revoked
 -- legacy grant never returns.
 legacy_access_at TEXT,
 created_at TEXT NOT NULL,
 CHECK (origin = 'legacy' OR legacy_access_at IS NULL),
 UNIQUE (team_id, machine_id),
 FOREIGN KEY (team_id, owner_user_id) REFERENCES team_memberships(team_id, user_id)
);
CREATE UNIQUE INDEX machine_registrations_identity ON machine_registrations(team_id, identity_key) WHERE identity_key <> '';
CREATE INDEX machine_registrations_owner ON machine_registrations(team_id, owner_user_id);

-- Connections inherit their registration's team.
CREATE TABLE connection_scopes (
 connection_id INTEGER PRIMARY KEY,
 machine_id INTEGER NOT NULL,
 team_id INTEGER NOT NULL,
 UNIQUE (team_id, connection_id),
 FOREIGN KEY (connection_id, machine_id) REFERENCES harness_connections(id, machine_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (team_id, machine_id) REFERENCES machine_registrations(team_id, machine_id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX connection_scopes_machine ON connection_scopes(machine_id);

-- Grants: a NULL grantee is the whole team; otherwise a member of the same
-- team. A legacy grant preserves pre-Teams shared access and is issued once.
CREATE TABLE machine_grants (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 team_id INTEGER NOT NULL,
 machine_id INTEGER NOT NULL,
 grantee_user_id INTEGER,
 origin TEXT NOT NULL CHECK (origin IN ('legacy', 'explicit')),
 granted_by_user_id INTEGER REFERENCES users(id),
 created_at TEXT NOT NULL,
 CHECK (origin = 'explicit' OR grantee_user_id IS NULL),
 FOREIGN KEY (team_id, machine_id) REFERENCES machine_registrations(team_id, machine_id) ON DELETE CASCADE,
 FOREIGN KEY (team_id, grantee_user_id) REFERENCES team_memberships(team_id, user_id)
);
CREATE UNIQUE INDEX machine_grants_team ON machine_grants(machine_id) WHERE grantee_user_id IS NULL;
CREATE UNIQUE INDEX machine_grants_member ON machine_grants(machine_id, grantee_user_id) WHERE grantee_user_id IS NOT NULL;
CREATE INDEX machine_grants_grantee ON machine_grants(team_id, grantee_user_id);

CREATE TABLE connection_grants (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 team_id INTEGER NOT NULL,
 connection_id INTEGER NOT NULL,
 grantee_user_id INTEGER,
 origin TEXT NOT NULL CHECK (origin IN ('legacy', 'explicit')),
 granted_by_user_id INTEGER REFERENCES users(id),
 created_at TEXT NOT NULL,
 CHECK (origin = 'explicit' OR grantee_user_id IS NULL),
 FOREIGN KEY (team_id, connection_id) REFERENCES connection_scopes(team_id, connection_id) ON DELETE CASCADE,
 FOREIGN KEY (team_id, grantee_user_id) REFERENCES team_memberships(team_id, user_id)
);
CREATE UNIQUE INDEX connection_grants_team ON connection_grants(connection_id) WHERE grantee_user_id IS NULL;
CREATE UNIQUE INDEX connection_grants_member ON connection_grants(connection_id, grantee_user_id) WHERE grantee_user_id IS NOT NULL;
CREATE INDEX connection_grants_grantee ON connection_grants(team_id, grantee_user_id);

-- An unredeemed pairing code is bound to the team and issuer it was issued
-- for. The issuer references the account (#894 checks membership at
-- redemption), so legacy issuers without a membership row stay writable.
CREATE TABLE pairing_code_scopes (
 code_id INTEGER PRIMARY KEY REFERENCES pairing_codes(id) ON DELETE CASCADE,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 issuer_user_id INTEGER NOT NULL REFERENCES users(id)
);

-- An enrollment key (ADR 0034) joins machines into the team it was created
-- for; its issuer references the account, like a pairing code's.
CREATE TABLE enrollment_key_scopes (
 key_id INTEGER PRIMARY KEY REFERENCES enrollment_keys(id) ON DELETE CASCADE,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 issuer_user_id INTEGER NOT NULL REFERENCES users(id)
);

-- Work: one visibility per tree, task and schedule; an owner exactly when
-- private, a member of the work's team. Automation fields (#899) default to
-- an explicit unknown.
CREATE TABLE tree_scopes (
 tree_id INTEGER PRIMARY KEY REFERENCES task_trees(id) ON DELETE CASCADE,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 visibility TEXT NOT NULL CHECK (visibility IN ('team', 'private')),
 owner_user_id INTEGER,
 CHECK ((visibility = 'private') = (owner_user_id IS NOT NULL)),
 UNIQUE (tree_id, team_id, visibility),
 UNIQUE (tree_id, team_id, visibility, owner_user_id),
 FOREIGN KEY (team_id, owner_user_id) REFERENCES team_memberships(team_id, user_id)
);

CREATE TABLE schedule_scopes (
 schedule_id INTEGER PRIMARY KEY,
 project_id INTEGER NOT NULL,
 team_id INTEGER NOT NULL,
 visibility TEXT NOT NULL CHECK (visibility IN ('team', 'private')),
 owner_user_id INTEGER,
 authorizer_user_id INTEGER,
 automation_state TEXT NOT NULL DEFAULT 'unknown'
  CHECK (automation_state IN ('unknown', 'authorized', 'confirmation_required', 'access_lost')),
 instruction_revision INTEGER NOT NULL DEFAULT 0 CHECK (instruction_revision >= 0),
 approved_revision INTEGER CHECK (approved_revision IS NULL OR approved_revision >= 0),
 CHECK ((visibility = 'private') = (owner_user_id IS NOT NULL)),
 CHECK (automation_state <> 'authorized' OR (authorizer_user_id IS NOT NULL AND approved_revision IS NOT NULL)),
 UNIQUE (schedule_id, team_id),
 FOREIGN KEY (schedule_id, project_id) REFERENCES schedules(id, project_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (team_id, project_id) REFERENCES project_scopes(team_id, project_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (team_id, owner_user_id) REFERENCES team_memberships(team_id, user_id),
 FOREIGN KEY (team_id, authorizer_user_id) REFERENCES team_memberships(team_id, user_id)
);

-- A task's tree link must match the tree's team, visibility and owner; its
-- schedule link the schedule's team. A NULL link copy is unchecked: legacy
-- joins (NULL to a tree) reach it through reconciliation.
CREATE TABLE task_scopes (
 task_id INTEGER PRIMARY KEY,
 project_id INTEGER NOT NULL,
 tree_id INTEGER,
 schedule_id INTEGER,
 team_id INTEGER NOT NULL,
 visibility TEXT NOT NULL CHECK (visibility IN ('team', 'private')),
 owner_user_id INTEGER,
 authorizer_user_id INTEGER,
 automation_state TEXT NOT NULL DEFAULT 'unknown'
  CHECK (automation_state IN ('unknown', 'authorized', 'confirmation_required', 'access_lost')),
 instruction_revision INTEGER NOT NULL DEFAULT 0 CHECK (instruction_revision >= 0),
 approved_revision INTEGER CHECK (approved_revision IS NULL OR approved_revision >= 0),
 CHECK ((visibility = 'private') = (owner_user_id IS NOT NULL)),
 CHECK (automation_state <> 'authorized' OR (authorizer_user_id IS NOT NULL AND approved_revision IS NOT NULL)),
 UNIQUE (task_id, team_id),
 UNIQUE (task_id, team_id, visibility),
 UNIQUE (task_id, team_id, visibility, owner_user_id),
 FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (task_id, tree_id) REFERENCES tasks(id, tree_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (task_id, schedule_id) REFERENCES tasks(id, schedule_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (team_id, project_id) REFERENCES project_scopes(team_id, project_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (tree_id, team_id, visibility) REFERENCES tree_scopes(tree_id, team_id, visibility) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (tree_id, team_id, visibility, owner_user_id) REFERENCES tree_scopes(tree_id, team_id, visibility, owner_user_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (schedule_id, team_id) REFERENCES schedule_scopes(schedule_id, team_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (team_id, owner_user_id) REFERENCES team_memberships(team_id, user_id),
 FOREIGN KEY (team_id, authorizer_user_id) REFERENCES team_memberships(team_id, user_id)
);
CREATE INDEX task_scopes_project ON task_scopes(project_id);
CREATE INDEX task_scopes_tree ON task_scopes(tree_id) WHERE tree_id IS NOT NULL;
CREATE INDEX task_scopes_schedule ON task_scopes(schedule_id) WHERE schedule_id IS NOT NULL;
CREATE INDEX task_scopes_team ON task_scopes(team_id, visibility, owner_user_id);

-- Both ends of a need share one team, visibility and owner.
CREATE TABLE task_need_scopes (
 task_id INTEGER NOT NULL,
 need_id INTEGER NOT NULL,
 team_id INTEGER NOT NULL,
 visibility TEXT NOT NULL CHECK (visibility IN ('team', 'private')),
 owner_user_id INTEGER,
 CHECK ((visibility = 'private') = (owner_user_id IS NOT NULL)),
 PRIMARY KEY (task_id, need_id),
 FOREIGN KEY (task_id, need_id) REFERENCES task_needs(task_id, need_id) ON DELETE CASCADE,
 FOREIGN KEY (task_id, team_id, visibility) REFERENCES task_scopes(task_id, team_id, visibility) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (task_id, team_id, visibility, owner_user_id) REFERENCES task_scopes(task_id, team_id, visibility, owner_user_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (need_id, team_id, visibility) REFERENCES task_scopes(task_id, team_id, visibility) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (need_id, team_id, visibility, owner_user_id) REFERENCES task_scopes(task_id, team_id, visibility, owner_user_id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX task_need_scopes_need ON task_need_scopes(need_id);

-- A handoff's source is in its target's team. The handoff follows its
-- target's visibility; its scope row goes with a deleted source.
CREATE TABLE handoff_scopes (
 handoff_id INTEGER PRIMARY KEY,
 task_id INTEGER NOT NULL,
 source_task_id INTEGER NOT NULL,
 team_id INTEGER NOT NULL,
 FOREIGN KEY (handoff_id, task_id, source_task_id) REFERENCES task_handoffs(id, task_id, source_task_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (task_id, team_id) REFERENCES task_scopes(task_id, team_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (source_task_id, team_id) REFERENCES task_scopes(task_id, team_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX handoff_scopes_source ON handoff_scopes(source_task_id);

-- Catalog evidence: a binding, an external project's group and historical
-- project, and a merge dismissal stay inside one team. Workspace and session
-- identities stay connection-local (inherited through the connection).
CREATE TABLE binding_scopes (
 binding_id INTEGER PRIMARY KEY,
 project_id INTEGER NOT NULL,
 connection_id INTEGER NOT NULL,
 team_id INTEGER NOT NULL,
 FOREIGN KEY (binding_id, project_id, connection_id) REFERENCES project_bindings(id, project_id, connection_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (team_id, project_id) REFERENCES project_scopes(team_id, project_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (team_id, connection_id) REFERENCES connection_scopes(team_id, connection_id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX binding_scopes_project ON binding_scopes(project_id);
CREATE INDEX binding_scopes_connection ON binding_scopes(connection_id);

CREATE TABLE external_project_scopes (
 connection_id INTEGER NOT NULL,
 external_id TEXT NOT NULL,
 workspace TEXT NOT NULL,
 team_id INTEGER NOT NULL,
 group_project_id INTEGER,
 historical_project_id INTEGER,
 PRIMARY KEY (connection_id, external_id, workspace),
 FOREIGN KEY (connection_id, external_id, workspace) REFERENCES external_projects(connection_id, external_id, workspace) ON DELETE CASCADE,
 FOREIGN KEY (connection_id, external_id, workspace, group_project_id) REFERENCES external_projects(connection_id, external_id, workspace, group_project_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (connection_id, external_id, workspace, historical_project_id) REFERENCES external_projects(connection_id, external_id, workspace, historical_project_id) ON UPDATE CASCADE ON DELETE CASCADE,
 FOREIGN KEY (team_id, connection_id) REFERENCES connection_scopes(team_id, connection_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (team_id, group_project_id) REFERENCES project_scopes(team_id, project_id) DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (team_id, historical_project_id) REFERENCES project_scopes(team_id, project_id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX external_project_scopes_group ON external_project_scopes(group_project_id) WHERE group_project_id IS NOT NULL;
CREATE INDEX external_project_scopes_historical ON external_project_scopes(historical_project_id) WHERE historical_project_id IS NOT NULL;

CREATE TABLE dismissal_scopes (
 project_id INTEGER NOT NULL,
 other_id INTEGER NOT NULL,
 team_id INTEGER NOT NULL,
 PRIMARY KEY (project_id, other_id),
 FOREIGN KEY (project_id, other_id) REFERENCES project_merge_dismissals(project_id, other_id) ON DELETE CASCADE,
 FOREIGN KEY (team_id, project_id) REFERENCES project_scopes(team_id, project_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED,
 FOREIGN KEY (team_id, other_id) REFERENCES project_scopes(team_id, project_id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX dismissal_scopes_other ON dismissal_scopes(other_id);

-- A staged file (no task or schedule yet) is bound to its team and uploader.
-- Attached files inherit their task's or schedule's scope.
CREATE TABLE staged_attachment_scopes (
 attachment_id INTEGER PRIMARY KEY REFERENCES task_attachments(id) ON DELETE CASCADE,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 uploader_user_id INTEGER NOT NULL REFERENCES users(id)
);

-- Notification delivery scope; receipts (notification_recipients) inherit it.
CREATE TABLE notification_scopes (
 notification_id INTEGER PRIMARY KEY REFERENCES notifications(id) ON DELETE CASCADE,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 visibility TEXT NOT NULL CHECK (visibility IN ('team', 'private')),
 owner_user_id INTEGER,
 CHECK ((visibility = 'private') = (owner_user_id IS NOT NULL)),
 FOREIGN KEY (team_id, owner_user_id) REFERENCES team_memberships(team_id, user_id)
);
CREATE INDEX notification_scopes_team ON notification_scopes(team_id, notification_id);

-- A browser device's delivery binding to a team. Session-bound like its
-- subscription: a data copy carries no rows.
CREATE TABLE push_subscription_teams (
 subscription_id INTEGER NOT NULL REFERENCES push_subscriptions(id) ON DELETE CASCADE,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 PRIMARY KEY (subscription_id, team_id)
);
CREATE INDEX push_subscription_teams_team ON push_subscription_teams(team_id);

-- Team settings beside the installation's global snippets.name and
-- preferences singleton. origin 'legacy' rows mirror the legacy row and are
-- rebuilt by reconciliation; 'team' rows belong to the team.
CREATE TABLE team_snippets (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 team_id INTEGER NOT NULL REFERENCES teams(id),
 name TEXT NOT NULL,
 body TEXT NOT NULL CHECK (body <> ''),
 project_id INTEGER,
 origin TEXT NOT NULL CHECK (origin IN ('legacy', 'team')),
 legacy_snippet_id INTEGER UNIQUE REFERENCES snippets(id) ON DELETE SET NULL,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 CHECK (origin = 'legacy' OR legacy_snippet_id IS NULL),
 UNIQUE (team_id, name),
 FOREIGN KEY (team_id, project_id) REFERENCES project_scopes(team_id, project_id) ON DELETE CASCADE
);

CREATE TABLE team_default_connections (
 team_id INTEGER PRIMARY KEY REFERENCES teams(id),
 connection_id INTEGER NOT NULL,
 origin TEXT NOT NULL CHECK (origin IN ('legacy', 'team')),
 FOREIGN KEY (team_id, connection_id) REFERENCES connection_scopes(team_id, connection_id) ON DELETE CASCADE
);

CREATE TABLE team_notification_preferences (
 team_id INTEGER NOT NULL,
 user_id INTEGER NOT NULL,
 notify_events TEXT NOT NULL CHECK (json_valid(notify_events) AND json_type(notify_events) = 'array'),
 origin TEXT NOT NULL CHECK (origin IN ('legacy', 'team')),
 PRIMARY KEY (team_id, user_id),
 FOREIGN KEY (team_id, user_id) REFERENCES team_memberships(team_id, user_id)
);

-- Structured results (#901), versioned, separate from acceptance evidence
-- and acceptance request input. An acceptance pins the publication it saw.
CREATE TABLE task_publications (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
 attempt INTEGER CHECK (attempt IS NULL OR attempt > 0),
 revision INTEGER NOT NULL CHECK (revision > 0),
 version INTEGER NOT NULL CHECK (version > 0),
 source TEXT NOT NULL CHECK (source IN ('report', 'observation')),
 summary TEXT,
 links TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(links) AND json_type(links) = 'array'),
 pr_url TEXT,
 commit_sha TEXT,
 created_at TEXT NOT NULL,
 UNIQUE (task_id, revision)
);
ALTER TABLE task_acceptances ADD COLUMN publication_id INTEGER REFERENCES task_publications(id);

-- Run initiator and owner stop disposition (#898, #900). NULL is a legacy
-- unknown, never inferred.
ALTER TABLE execution_attempts ADD COLUMN initiator_user_id INTEGER REFERENCES users(id);
ALTER TABLE execution_attempts ADD COLUMN initiator_kind TEXT CHECK (initiator_kind IN ('user', 'automation', 'agent'));
ALTER TABLE execution_attempts ADD COLUMN authorizer_user_id INTEGER REFERENCES users(id);
ALTER TABLE execution_attempts ADD COLUMN stop_disposition TEXT CHECK (stop_disposition IN ('finish', 'stop'));
ALTER TABLE execution_attempts ADD COLUMN stop_requested_by_user_id INTEGER REFERENCES users(id);
ALTER TABLE execution_attempts ADD COLUMN stop_requested_at TEXT CHECK (
 (stop_requested_at IS NULL) = (stop_disposition IS NULL) AND
 (initiator_kind IS NULL OR initiator_kind = 'automation' OR initiator_user_id IS NOT NULL)
);

-- The verified account and team behind a claim (#902). NULL: legacy unverified.
ALTER TABLE agent_claims ADD COLUMN account_user_id INTEGER REFERENCES users(id);
ALTER TABLE agent_claims ADD COLUMN team_id INTEGER REFERENCES teams(id) CHECK ((account_user_id IS NULL) = (team_id IS NULL));
