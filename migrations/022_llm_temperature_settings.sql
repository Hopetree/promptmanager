-- 022_llm_temperature_settings.sql —— 全局温度设置与模型级温度覆盖
-- llm_temperature_settings：统一配置默认温度与允许的温度范围（min/max）；
-- llm_models.temperature_custom：是否单独设置温度；0 时跟随全局默认温度。
-- 已存在的模型保持原有独立温度（默认 1）。

CREATE TABLE IF NOT EXISTS llm_temperature_settings (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  default_temperature REAL NOT NULL DEFAULT 0.2,
  min_temperature REAL NOT NULL DEFAULT 0,
  max_temperature REAL NOT NULL DEFAULT 2,
  updated_at TEXT NOT NULL
);

INSERT OR IGNORE INTO llm_temperature_settings (id, default_temperature, min_temperature, max_temperature, updated_at)
VALUES (1, 0.2, 0, 2, '2026-12-22T00:00:00.000Z');

ALTER TABLE llm_models ADD COLUMN temperature_custom INTEGER NOT NULL DEFAULT 1;
