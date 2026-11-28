<div align="center">

# 流明集（Lumilio Photos）

**简体中文** | [English](README.en.md)

<img width="128" height="148" alt="流明集标志" src="https://github.com/user-attachments/assets/9e51f2dd-af9c-47da-9232-cff9a6e6bf4f" />

为个人照片与视频收藏打造的本地优先管理工具。

[![Go](https://img.shields.io/badge/Go-1.25-00ADD8?style=for-the-badge&logo=go)](https://go.dev/)
[![React](https://img.shields.io/badge/React-19-61DAFB?style=for-the-badge&logo=react)](https://react.dev/)
[![SQLite](https://img.shields.io/badge/SQLite-3-003B57?style=for-the-badge&logo=sqlite&logoColor=f5f5f5)](https://sqlite.org/)
[![License: GPL v3](https://img.shields.io/badge/License-GPLv3-blue?style=for-the-badge&logo=gnu)](LICENSE)

</div>

> [!WARNING]
> 流明集是一款免费、开源且仍在积极开发中的 beta 软件。升级前请备份重要资源库，并阅读发布说明以了解当前限制。

流明集将原始文件和应用数据保存在你所控制的基础设施上，为大型照片与视频收藏提供浏览、导入、整理、搜索和处理的一体化工作空间。AI 辅助功能完全可选；即使没有模型服务或外部 AI 提供商，基础照片管理功能仍可正常使用。

## 主要功能

- 本地优先的照片与视频管理，以及边界清晰的资源库
- 相册、人物、地点、堆叠、收藏与重复文件管理
- 上传、目录扫描、元数据提取、缩略图生成与转码
- 基于照片与视频元数据的搜索与筛选
- 通过 Lumen 提供可选的图像语义分析、人物识别、OCR文字识别和BioCLIP物种识别
- 响应式 Web 界面，以及 macOS 和 Windows 桌面应用
- 多用户身份验证，并可选启用 MFA 和 Passkey

## 安装

请根据照片收藏的运行环境选择合适的发行方式：

| 运行环境 | 推荐方式 |
| --- | --- |
| macOS（Apple Silicon） | 从 [GitHub Releases](https://github.com/EdwinZhanCN/Lumilio-Photos/releases) 下载 `.dmg` |
| Windows 10/11（x64） | 从 [GitHub Releases](https://github.com/EdwinZhanCN/Lumilio-Photos/releases) 下载 `setup.exe` |
| Linux 服务器或 NAS | 使用下方基于已发布镜像的 Docker Compose 配置 |
| 贡献者开发环境 | 阅读[贡献指南](CONTRIBUTING.md) |

桌面应用包含嵌入式 SQLite catalog 和所需媒体工具。应用运行在 Windows 系统托盘或 macOS 菜单栏中，并通过默认浏览器打开 `http://localhost:6680`。各平台的详细步骤和当前签名限制请参阅[安装指南](site/docs/zh-cn/user-manual/introduction/installation.md)。

### Docker Compose

Docker 交付面向安装了 Docker Engine 与 Compose 2.23.1+ 的 Linux 主机。
请下载 GitHub Release 附带的 Server bundle；其中的 `.env` 已按 OCI digest
固定对应的 multi-architecture 镜像：

```bash
VERSION=release-version
tar -xzf "Lumilio-Photos-v${VERSION}-server.tar.gz"
cd "Lumilio-Photos-v${VERSION}-server"
mkdir -p ./lumilio/media ./lumilio/app-state
docker compose up -d --wait
```

启动后打开 `http://Linux主机IP:6680`。不需要先购买域名、配置 HTTPS 或生成
TOML。默认数据目录为 `./lumilio/media` 和 `./lumilio/app-state`，也可以通过
`LUMILIO_STORAGE` 与 `LUMILIO_STATE` 指定其他位置。
Compose 使用长语法并设置 `create_host_path: false`；因此自定义目录也必须先创建，
路径拼写错误会直接失败，不会静默生成一个空目录。

需要 HTTPS 时，可在基础部署完成后使用已有反向代理、
[`caddy.compose.yml`](deploy/compose/caddy.compose.yml) 或
[`acme.compose.yml`](deploy/compose/acme.compose.yml)。详细步骤与安全边界见
[安装指南](site/docs/zh-cn/user-manual/introduction/installation.md)和
[HTTPS 与通行密钥](site/docs/zh-cn/user-manual/help/https.md)。

## 参与贡献

开发环境准备、生成代码流程、测试方式和提交约定统一放在
[CONTRIBUTING.md](CONTRIBUTING.md)。

## 可选的 Lumen Intelligence

图像语义分析、人物识别、OCR文字识别和BioCLIP物种识别由独立的
[Lumi](https://github.com/EdwinZhanCN/lumi) 推理节点提供。这些功能
需要用户主动启用，不会影响媒体的导入、浏览和基础整理功能。

- 桌面端在 **设置… → Lumen Intelligence** 中选择能力和运行时后安装。流明集会下载、校验、运行并管理与当前版本配套的 Lumi。
- Docker 部署用 `docker compose --profile ml up -d` 在 Server 旁运行 Lumi；其他电脑可用 Lumi 的安装脚本或 `lumi.compose.yml` 运行节点，流明集通过 mDNS 自动发现。详见[连接或运行 Lumen Intelligence 节点](site/docs/zh-cn/user-manual/use/lumen-node.md)。

## 文档

- [用户安装指南](site/docs/zh-cn/user-manual/introduction/installation.md)
- [用户手册](site/docs/zh-cn/user-manual/features/index.md)
- [贡献指南](CONTRIBUTING.md)
- [工程协作指南](AGENTS.md)

## 开源许可

流明集使用 [GNU General Public License v3.0](LICENSE) 许可证发布。
