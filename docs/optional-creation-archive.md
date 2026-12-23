# 历史创作表的可选归档与回滚

默认原样保留所有旧表，无需执行 SQL。以下语句只做同库改名，不释放磁盘空间，不随构建或启动执行。适用于 MySQL、PostgreSQL 和支持外键改名的 SQLite（建议 3.26+，关闭 legacy_alter_table）。

## 执行前

1. 停止旧版所有写入，确认在途任务已完成或已核账。新版继续轮询中转任务，不再恢复旧版创作流程。
2. 完成加密备份并验证恢复。限制归档表及备份访问，尤其是 `director_user_tokens` 中的历史明文密钥副本。不要修改 `tokens`、`tasks`、`assets`、`source_assets`、计费日志或对象存储。
3. 逐表核对当前库、表名、行数、外键、视图及权限。以下清单包含 16 个模型表、3 个关联表以及更早版本的 `director_video_merges`。仅选择实际存在且目标名未占用的表。如果有外部依赖，先保留原名。
4. 在备份副本演练。PostgreSQL 和 SQLite 可在事务内核对后提交。MySQL DDL 会隐式提交，逐条记录成功的改名，失败即停止。改名后复核表行数、外键与权限。

## 可选归档 SQL

```sql
ALTER TABLE director_episode_characters RENAME TO archived_director_episode_characters;
ALTER TABLE director_episode_scenes RENAME TO archived_director_episode_scenes;
ALTER TABLE director_storyboard_characters RENAME TO archived_director_storyboard_characters;
ALTER TABLE canvas_generations RENAME TO archived_canvas_generations;
ALTER TABLE canvas_projects RENAME TO archived_canvas_projects;
ALTER TABLE director_asset_categories RENAME TO archived_director_asset_categories;
ALTER TABLE director_assets RENAME TO archived_director_assets;
ALTER TABLE director_characters RENAME TO archived_director_characters;
ALTER TABLE director_edit_projects RENAME TO archived_director_edit_projects;
ALTER TABLE director_entity_assets RENAME TO archived_director_entity_assets;
ALTER TABLE director_episodes RENAME TO archived_director_episodes;
ALTER TABLE director_image_generations RENAME TO archived_director_image_generations;
ALTER TABLE director_model_settings RENAME TO archived_director_model_settings;
ALTER TABLE director_projects RENAME TO archived_director_projects;
ALTER TABLE director_props RENAME TO archived_director_props;
ALTER TABLE director_scenes RENAME TO archived_director_scenes;
ALTER TABLE director_storyboards RENAME TO archived_director_storyboards;
ALTER TABLE director_user_tokens RENAME TO archived_director_user_tokens;
ALTER TABLE director_video_generations RENAME TO archived_director_video_generations;
ALTER TABLE director_video_merges RENAME TO archived_director_video_merges;
```

## 回滚 SQL

先停写并确认原名未被重新使用，再仅对成功归档的表逆序执行。若新旧两张表并存，停止操作并从备份核查差异，避免覆盖。核对行数、权限与引用后方可启动旧版。旧版本身含清理旧表及旧列的启动迁移，回退程序前应单独审查。

```sql
ALTER TABLE archived_director_video_merges RENAME TO director_video_merges;
ALTER TABLE archived_director_video_generations RENAME TO director_video_generations;
ALTER TABLE archived_director_user_tokens RENAME TO director_user_tokens;
ALTER TABLE archived_director_storyboards RENAME TO director_storyboards;
ALTER TABLE archived_director_scenes RENAME TO director_scenes;
ALTER TABLE archived_director_props RENAME TO director_props;
ALTER TABLE archived_director_projects RENAME TO director_projects;
ALTER TABLE archived_director_model_settings RENAME TO director_model_settings;
ALTER TABLE archived_director_image_generations RENAME TO director_image_generations;
ALTER TABLE archived_director_episodes RENAME TO director_episodes;
ALTER TABLE archived_director_entity_assets RENAME TO director_entity_assets;
ALTER TABLE archived_director_edit_projects RENAME TO director_edit_projects;
ALTER TABLE archived_director_characters RENAME TO director_characters;
ALTER TABLE archived_director_assets RENAME TO director_assets;
ALTER TABLE archived_director_asset_categories RENAME TO director_asset_categories;
ALTER TABLE archived_canvas_projects RENAME TO canvas_projects;
ALTER TABLE archived_canvas_generations RENAME TO canvas_generations;
ALTER TABLE archived_director_storyboard_characters RENAME TO director_storyboard_characters;
ALTER TABLE archived_director_episode_scenes RENAME TO director_episode_scenes;
ALTER TABLE archived_director_episode_characters RENAME TO director_episode_characters;
```
