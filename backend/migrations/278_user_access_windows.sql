-- 用户级时段访问控制规则：限制指定用户在特定分组/模型下仅允许在配置的星期与时间窗内调用。
-- 同一 (group_id, model) 命中多条启用规则时按并集（白名单）生效；未命中任何启用规则时不限制。
CREATE TABLE IF NOT EXISTS user_access_windows (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id BIGINT NULL REFERENCES groups(id) ON DELETE CASCADE,
    models JSONB NOT NULL DEFAULT '[]'::jsonb,
    weekdays JSONB NOT NULL DEFAULT '[]'::jsonb,
    start_time VARCHAR(5) NOT NULL,
    end_time VARCHAR(5) NOT NULL,
    timezone VARCHAR(64) NOT NULL DEFAULT 'Asia/Shanghai',
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_user_access_windows_models_array CHECK (jsonb_typeof(models) = 'array'),
    CONSTRAINT chk_user_access_windows_weekdays_array CHECK (jsonb_typeof(weekdays) = 'array'),
    CONSTRAINT chk_user_access_windows_start_time_fmt CHECK (start_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    CONSTRAINT chk_user_access_windows_end_time_fmt CHECK (end_time ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    CONSTRAINT chk_user_access_windows_non_empty_span CHECK (start_time <> end_time),
    CONSTRAINT chk_user_access_windows_timezone_non_empty CHECK (length(btrim(timezone)) > 0)
);

CREATE INDEX IF NOT EXISTS idx_user_access_windows_user_id_id
    ON user_access_windows (user_id, id);

CREATE INDEX IF NOT EXISTS idx_user_access_windows_user_enabled
    ON user_access_windows (user_id)
    WHERE enabled = TRUE;

COMMENT ON TABLE user_access_windows IS
    '用户级周期性时段访问控制规则（白名单）；支持按分组/模型与跨午夜窗口';
COMMENT ON COLUMN user_access_windows.group_id IS
    '目标分组 ID；NULL 表示匹配该用户的所有分组';
COMMENT ON COLUMN user_access_windows.models IS
    '目标模型清单（JSON 字符串数组，不区分大小写，支持末尾 * 通配）；空数组表示匹配全部模型';
COMMENT ON COLUMN user_access_windows.weekdays IS
    '允许的 ISO 星期几数组（1=周一 .. 7=周日）；空数组表示每天';
COMMENT ON COLUMN user_access_windows.start_time IS
    '允许窗口开始时间（HH:MM，00:00-23:59，含端点）';
COMMENT ON COLUMN user_access_windows.end_time IS
    '允许窗口结束时间（HH:MM，00:00-23:59，不含端点；小于 start_time 表示跨午夜）';
COMMENT ON COLUMN user_access_windows.timezone IS
    'IANA 时区名称（默认 Asia/Shanghai）';
