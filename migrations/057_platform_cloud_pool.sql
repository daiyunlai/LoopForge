-- Author: DaiYunLai
-- Created: 2026-12-10 22:25:00 +08:00
-- Description: 为 platform_runner_settings 表增加云端执行机器池模式字段 cloud_pool_mode。

ALTER TABLE platform_runner_settings ADD COLUMN cloud_pool_mode VARCHAR(32) NOT NULL DEFAULT '';
