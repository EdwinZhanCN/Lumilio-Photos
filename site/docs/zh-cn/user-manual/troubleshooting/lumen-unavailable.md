---
title: "Lumen Intelligence 节点不可用"
description: "检查节点进程、发现、网络、能力方案和任务健康。"
page_id: "troubleshooting/lumen-unavailable"
audience: "所有用户"
platform: "Desktop、Server"
baseline_commit: "39ea5c48293ee4197aec4da6b0a5c803b78821aa"
last_verified: "2026-11-28"
verification_status: "verified"
---

<!--
code-evidence:
- desktop/internal/lumen
- server/internal/service/lumen_service.go
- deploy/compose/compose.yml
- deploy/compose/lumi.compose.yml
-->

# Lumen Intelligence 节点不可用

“已发现节点”表示服务看到了节点身份；“活跃节点”表示当前健康；具体任务“可用”还要求节点声明并能执行该任务。

## Desktop

在 **设置… → Lumen Intelligence** 查看 Lumi 安装、当前版本、每个模型的阶段、缓存和日志。主 Server 正常而 Lumi 子进程失败时，基础照片管理应继续可用。若提示本机已有不由 Lumilio Photos 启动的 Lumi，Desktop 会使用该节点；用 `lumi stop` 停止它后，Desktop 才能运行自己的 Lumi。

## Docker 或独立节点

用 `lumi status` 或 `docker exec lumi lumi status` 确认所需模型已就绪，用 `lumi logs` 查看下载与运行时错误；确认模型缓存可写、GPU 已传入容器（日志中 `lumi: runtime cuda` 或 Vulkan 设备列表）、gRPC 地址从流明集 Server 所在网络可达。主机网络、容器网络和浏览器网络是不同视角。

## 发现问题

mDNS 适合可信局域网，但跨网段、VPN 或受限容器网络可能无法发现。此时使用明确静态地址，并记录节点和 Server 之间的实际连接路径。
