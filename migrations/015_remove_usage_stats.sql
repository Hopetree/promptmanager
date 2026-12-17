-- 015_remove_usage_stats.sql —— 下线使用统计：删除统计表与令牌最近使用时间字段
-- 提示词的 use_count / last_used_at 一直由 usage_events 实时聚合，无独立列；接口层同步移除。

DROP TABLE IF EXISTS usage_events;
ALTER TABLE api_tokens DROP COLUMN last_used_at;
