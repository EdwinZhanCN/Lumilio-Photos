---
title: "连接或运行 Lumen Intelligence 节点"
description: "在 Desktop 或 Docker 场景中建立节点，并从能力状态验证任务。"
page_id: "use/lumen-node"
audience: "管理员、高级用户"
platform: "Desktop、Server"
baseline_commit: "39ea5c48293ee4197aec4da6b0a5c803b78821aa"
last_verified: "2026-11-28"
verification_status: "verified-with-todo"
---

<!--
code-evidence:
- desktop/internal/lumen
- deploy/compose/compose.yml
- deploy/compose/lumi.compose.yml
- server/internal/service/lumen_service.go
-->

# 连接或运行 Lumen Intelligence 节点

## Desktop 本机节点

在菜单栏或托盘打开 **设置…** → **Lumen Intelligence**，选择要开启的能力、语义模型、物种目录、**运行时**和**模型缓存**，然后点 **安装**。Desktop 下载与当前版本配套的 Lumi 发布、校验其校验和，再启动它；首次启动会按模型显示下载进度，全部就绪前任务无法执行。

Lumi 作为独立受监督子进程运行，不与流明集 Server 混成同一个进程；退出 Desktop 时会停止它。Desktop 的节点只服务本机：它只监听回环地址，也不在局域网上公告自己。如果本机已有不由 Desktop 启动的 Lumi 在运行，Desktop 会提示并直接使用该节点，而不是再启动一个。安装或配置失败时，应查看 Desktop 中的 Lumi 状态与日志。

## 另一台电脑上的 Lumi

macOS（Apple Silicon）和 Linux（x86-64、ARM64）：

~~~bash
curl -fsSL https://lumi.lumilio.org/install.sh | sh
lumi
~~~

Windows（x86-64、ARM64），在 PowerShell 中：

~~~powershell
irm https://lumi.lumilio.org/install.ps1 | iex
lumi
~~~

`lumi` 打开配置界面，选择能力、运行时（CPU、Metal、CUDA 或 Vulkan）和网络设置后应用即可启动 `lumid`。之后可用 `lumi status`、`lumi logs -f`、`lumi restart` 和 `lumi update` 维护。节点监听 `0.0.0.0:50051` 并通过 mDNS 公告，需要在该电脑的防火墙中放行 TCP 50051 和 mDNS。

## Docker 节点

在 Server 所在主机上，官方 `compose.yml` 已经在 `ml` profile 中包含 Lumi：`docker compose --profile ml up -d` 同时启动 Server 和 Lumi；不带 `--profile ml` 时只运行流明集。在另一台 Linux 机器上，使用同一发布中的 `lumi.compose.yml`：`docker compose -f lumi.compose.yml up -d`。

两者都使用主机网络，便于 mDNS 发现，不要改为 bridge 网络。同一个镜像支持 CPU、CUDA 和 Vulkan：NVIDIA 需要 NVIDIA Container Toolkit 并启用 `gpus: all`；Intel 或 AMD 需要映射 `/dev/dri` 并设置 `LUMI_RUNTIME=vulkan`（实验性）。能力、运行时和下载源通过 `.env` 中的 `LUMI_*` 变量设置；文档站的配置向导可以生成这些内容。模型保存在 `lumi-home` 卷中，重建容器不会重新下载。

## 验证

1. 用 `lumi status`（容器内为 `docker exec lumi lumi status`）确认所需模型已就绪，且节点网络可达。
2. 在流明集设置中刷新能力状态。
3. 检查已发现节点数和活跃节点数。
4. 确认目标任务同时显示“启用”和“可用”。
5. 用少量媒体触发索引并观察任务队列。

<!-- TODO(lumen-network-contract): 节点可以在本机、局域网或其他静态地址，文档不应统一称“本地 AI”。可选术语：本机节点、受控网络节点、远程节点。 -->
