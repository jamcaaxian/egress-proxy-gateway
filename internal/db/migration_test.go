package db

import (
	"path/filepath"
	"testing"
)

func TestUpgradeLegacyRowsWithDuplicateNames(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "legacy state")
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Restore the schema features that differ from a v1 database and create
	// representative pre-upgrade rows using the old storage layout.
	for _, statement := range []string{
		"DROP INDEX idx_nodes_name", "DROP INDEX idx_nodes_remote_key",
		"DROP TRIGGER session_node_insert", "DROP TRIGGER session_node_update",
		"DROP TRIGGER node_session_delete", "DROP TRIGGER node_subscription_insert",
		"DROP TRIGGER node_subscription_update", "DROP TRIGGER subscription_node_delete",
		"ALTER TABLE nodes DROP COLUMN remote_key", "ALTER TABLE admins DROP COLUMN auth_version",
		"UPDATE schema_version SET version=1",
		`INSERT INTO admins(username,password_hash,role,enabled,created_at,updated_at)
		 VALUES ('legacy','fixture-hash','admin',1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO nodes(name,server,port,protocol,created_at,updated_at)
		 VALUES ('legacy node','first.example.net',443,'http','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
		        ('legacy node','second.example.net',443,'http','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
		`INSERT INTO sessions(client_ip,node_id,assigned_at,last_seen_at)
		 VALUES ('192.0.2.10',2,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
		        ('192.0.2.11',999,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
	} {
		if _, err := store.DB().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	admin, err := upgraded.GetAdminByUsername("legacy")
	if err != nil || admin.AuthVersion != 1 {
		t.Fatalf("legacy administrator not retained: %v", err)
	}
	nodes, err := upgraded.ListNodes("")
	if err != nil || len(nodes) != 2 || nodes[0].Name != "legacy node" || nodes[1].Name == nodes[0].Name {
		t.Fatalf("legacy nodes not deduplicated: %v %v", nodes, err)
	}
	sessions, err := upgraded.ListSessions()
	if err != nil || len(sessions) != 1 || sessions[0].NodeID != nodes[1].ID {
		t.Fatalf("valid legacy session not preserved: %v %v", sessions, err)
	}
}
