package migrations

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUserAccessWindowsMigration(t *testing.T) {
	content, err := FS.ReadFile("278_user_access_windows.sql")
	require.NoError(t, err)

	sql := string(content)
	require.Contains(t, sql, "CREATE TABLE IF NOT EXISTS user_access_windows")
	require.Contains(t, sql, "REFERENCES users(id) ON DELETE CASCADE")
	require.Contains(t, sql, "REFERENCES groups(id) ON DELETE CASCADE")
	require.Contains(t, sql, "chk_user_access_windows_non_empty_span")
	require.Contains(t, sql, "idx_user_access_windows_user_id_id")
	require.Contains(t, sql, "idx_user_access_windows_user_enabled")
}
