import { DownOutlined, TagsOutlined, UpOutlined } from '@ant-design/icons';
import { useMemo, useState } from 'react';
import { Card, Flex, Space, Typography } from 'antd';
import type { Tag } from '../types';

interface TagPanelProps {
  tags: Tag[];
  selected: string | null;
  onSelect: (name: string | null) => void;
}

/**
 * 标签筛选（FR-50 / D-24）：**胶囊云**（参考 PromptHub）——
 * 浅灰底圆角胶囊 + `#` 前缀 + 深灰字，`flex-wrap` 流式换行；每个标签只保留自身的条目计数。
 * 标题行不再重复展示标签总数；**不提供增删改**（标签随 prompt 编辑产生/清理）。
 * 锚点：容器 `pm-tag-cloud`、每个胶囊 `pm-tag-chip`。
 */
const TAG_COLLAPSED_LIMIT = 8;

export default function TagPanel({ tags, selected, onSelect }: TagPanelProps) {
  const [expanded, setExpanded] = useState(false);
  const visibleTags = useMemo(() => {
    if (expanded || tags.length <= TAG_COLLAPSED_LIMIT) return tags;
    const shown = tags.slice(0, TAG_COLLAPSED_LIMIT);
    // 当前选中的标签即使不在前 N 个里也要展示，避免筛选状态不可见
    if (selected !== null && !shown.some((tag) => tag.name === selected)) {
      const active = tags.find((tag) => tag.name === selected);
      if (active !== undefined) shown.push(active);
    }
    return shown;
  }, [expanded, selected, tags]);
  const canToggle = tags.length > TAG_COLLAPSED_LIMIT;

  return (
    <Card
      size="small"
      title={
        <Space size={4}>
          <TagsOutlined />
          标签
        </Space>
      }
      extra={<span className="pm-sidebar-section-count">{tags.length}</span>}
      styles={{ body: { padding: 8 } }}
    >
      {tags.length === 0 ? (
        <Typography.Text type="secondary" style={{ fontSize: 12 }}>
          还没有标签
        </Typography.Text>
      ) : (
        <Flex vertical gap={6}>
          <Flex wrap gap={6} data-testid="pm-tag-cloud">
            {visibleTags.map((tag) => {
              const active = tag.name === selected;
              return (
                <span
                  key={tag.name}
                  data-testid="pm-tag-chip"
                  data-selected={active ? 'true' : 'false'}
                  className={active ? 'pm-tag-chip pm-tag-chip-active' : 'pm-tag-chip'}
                  title={`${tag.name}（${String(tag.count)} 条）`}
                  onClick={() => onSelect(active ? null : tag.name)}
                >
                  #{tag.name}
                  <span className="pm-tag-count">{tag.count}</span>
                </span>
              );
            })}
          </Flex>
          {canToggle && (
            <button
              type="button"
              className="pm-tag-toggle"
              data-testid="pm-tag-toggle"
              onClick={() => setExpanded((value) => !value)}
              aria-expanded={expanded}
            >
              {expanded ? (
                <>
                  收起标签 <UpOutlined />
                </>
              ) : (
                <>
                  展开全部 {tags.length} 个标签 <DownOutlined />
                </>
              )}
            </button>
          )}
        </Flex>
      )}
    </Card>
  );
}
