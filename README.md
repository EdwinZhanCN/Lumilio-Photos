<div align="center">

# 流明集（Lumilio Photos）

**简体中文** | [English](README.en.md)

<img width="128" height="148" alt="流明集标志" src="https://github.com/user-attachments/assets/9e51f2dd-af9c-47da-9232-cff9a6e6bf4f" />

为个人照片与视频收藏打造的本地优先管理工具。

[![Go](https://img.shields.io/badge/Go-1.25-00ADD8?style=for-the-badge&logo=go)](https://go.dev/)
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
- 响应式 Web 界面，由服务器直接提供
- 多用户身份验证，并可选启用 MFA 和 Passkey

## 安装

当前版本还没有发布镜像或安装包，需要从源码构建；[GitHub Release](https://github.com/EdwinZhanCN/Lumilio-Photos/releases)
里的安装包都是上一版。在安装了 Git、Docker Engine 与 Compose 2.23.1+ 的 Linux 主机或 NAS 上运行：

```bash
git clone https://github.com/EdwinZhanCN/Lumilio-Photos.git
cd Lumilio-Photos
docker compose -f deploy/compose/dev.compose.yml up -d --build
```

第一次构建需要一些时间。启动后打开 `http://Linux主机IP:6680`，不需要先购买域名、配置 HTTPS 或生成 TOML。
这样启动时，媒体和应用数据保存在 Docker 卷里，适合试用。

要把它们放在自己的目录里，用刚构建的镜像启动部署用的 Compose 文件。它是一个新的实例，不会带上 Docker 卷里的数据：

```bash
docker compose -f deploy/compose/dev.compose.yml down
export LUMILIO_IMAGE=lumilio-photos:dev
export LUMILIO_STORAGE="$HOME/lumilio/media" LUMILIO_STATE="$HOME/lumilio/app-state"
mkdir -p "$LUMILIO_STORAGE" "$LUMILIO_STATE"
docker compose -f deploy/compose/compose.yml up -d --wait
```

Compose 使用长语法并设置 `create_host_path: false`，因此目录必须先创建；路径拼写错误会直接失败，
不会静默生成一个空目录。

需要 HTTPS 域名时，保留上面的 `export`，再启用同一个 Compose 文件的 `caddy` profile：

```bash
LUMILIO_CONFIG=/app/config/docker-caddy.toml LUMILIO_DOMAIN=photos.example.com \
  docker compose -f deploy/compose/compose.yml --profile caddy up -d --wait
```

## 可选的 Lumen Intelligence

图像语义分析、人物识别、OCR文字识别和BioCLIP物种识别由独立的
[Lumi](https://github.com/EdwinZhanCN/lumi) 推理节点提供。这些功能需要用户主动启用，
不会影响媒体的导入、浏览和基础整理功能。

在同样的 `export` 下，`docker compose -f deploy/compose/compose.yml --profile ml up -d`
在服务器旁运行 Lumi；其他电脑可用 Lumi 的安装脚本或 `lumi.compose.yml` 运行节点，流明集通过 mDNS 自动发现。详见
[连接或运行 Lumen Intelligence 节点](site/docs/zh-cn/user-manual/use/lumen-node.md)。

## 参与贡献

开发环境准备、生成文件、测试方式和提交约定统一放在 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 文档

- [用户手册](site/docs/zh-cn/user-manual/index.md)（内容仍是上一版）
- [贡献指南](CONTRIBUTING.md)
- [工程协作指南](AGENTS.md)

## 开源许可

流明集使用 [GNU General Public License v3.0](LICENSE) 许可证发布。
