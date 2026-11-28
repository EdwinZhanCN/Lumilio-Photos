---
title: "Lumen 集成边界"
description: "通过锁文件、协议和能力发现维护流明集与 Lumen Intelligence 的连接。"
page_id: "developer/lumen-integration"
audience: "开发者"
platform: "Desktop、Server"
baseline_commit: "39ea5c48293ee4197aec4da6b0a5c803b78821aa"
last_verified: "2026-11-28"
verification_status: "verified"
---

<!--
code-evidence:
- lumen.lock.json
- taskfile.yml
- server/internal/service/lumen_service.go
- desktop/internal/lumen/release_catalog.go
- deploy/compose
-->

# Lumen 集成边界

流明集通过 `lumen.lock.json` 固定消费的 Lumi 发布：只有 `release` 是选择的，提交、`SHA256SUMS`、容器镜像 `tag@digest`、Desktop 发布目录和 control proto 的哈希都由 `task lumen:sync` 派生，并同时改写两个 Compose 文件的 `image:` 行。`task lumen:check` 离线检查锁、目录与 Compose 镜像一致；`task lumen:verify` 对照 GitHub 和 GHCR 证明它们，并要求 Lumi 的 `control.proto` 与 Lumen SDK 生成的 `controlv2` 结构一致。`desktop/internal/lumen/release_catalog.go` 是生成文件，不应手工维护；流程见 `docs/lumen-catalog.md`。

Server 通过 Lumen SDK 的 Home Native v2 客户端（`pkg/homenative`）使用节点：节点在 gRPC `Describe` 中声明自己提供的契约与模型，mDNS（`_homenative._tcp`）只提供地址。Server 不应假定节点一定存在。能力层按任务报告启用与可用，缺失节点时基础照片管理必须继续启动。新增任务对应一个 Home Native 契约（如 `hn.ocr/1`），不修改协议本身；需要同时更新 `service.lumenTasks` 的契约映射、队列、设置、错误处理、前端状态和文档。

官方 Compose（`compose.yml` 的 `ml` profile 与 `lumi.compose.yml`）使用主机网络以支持 mDNS；同一镜像覆盖 CPU、CUDA 和 Vulkan，GPU 通过 `gpus: all` 或映射 `/dev/dri` 传入。Desktop 用已安装的 `lumi apply --no-start` 生成配置，自己监督 `lumid`，通过 control v2 读取状态并用 `Shutdown` 停止它。改变网络模型需要同步修改验证门禁，而不是只改示例文件。

跨仓库兼容应通过版本和协议握手表达，不依赖开发机器上的相邻源码目录。
