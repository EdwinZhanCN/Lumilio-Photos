---
title: "资源库存储目录"
description: "列出资源库的标准目录、各自的用途、能否删除以及是否需要备份。"
page_id: "reference/storage-layout"
audience: "所有用户"
platform: "Desktop、Server"
baseline_commit: "c2fd359863d31d0f533dd38eddeecb6a997c3416"
last_verified: "2026-11-16"
verification_status: "verified"
---

<!--
code-evidence:
- server/internal/storage/layout/classes.go
- server/internal/storage/layout/paths.go
- server/internal/storage/layout/tree.go
- server/internal/storage/recovery/startup.go
- server/internal/foundation/logging/logger.go
-->

# 资源库存储目录

每个资源库都是一个普通文件夹。原始文件留在你放置的位置；Lumilio 自己的数据只放在一个隐藏文件夹 `.lumilio/` 中，并按数据的性质和处理方式分类。

```text
<资源库>/
├── .lumiliorepo          资源库的标识与设置
├── .lumiliorepo.lock     服务器使用该资源库期间持有
├── inbox/                上传和云导入的落地位置
├── <你的文件夹>/          原始文件
└── .lumilio/
    ├── user/             人工创作的内容：Studio 编辑、资产 sidecar
    ├── trash/            已删除的原始文件，保留到回收站过期
    ├── cache/            缩略图、网页版本、波形、人脸裁切
    ├── work/             进行中的上传和写入
    ├── quarantine/       等待你决定的字节
    └── logs/             该资源库的操作日志和错误日志
```

Lumilio 还可能在 `.lumiliorepo` 旁边创建名为 `.lumilio-tmp-…` 的短暂文件；它们会自行消失，也从不被当作媒体。

## 各目录的内容

| 目录 | 内容 | 可以删除吗？ | 需要备份吗？ |
| --- | --- | --- | --- |
| `user/` | Studio 编辑和资产 sidecar。由人创作，无法重建。 | 否 | 是 |
| `trash/` | 你删除的原始文件，直到回收站的保留期使其过期。 | 只能通过回收站 | 是 |
| `cache/` | 缩略图、可在网页播放的版本、波形和人脸裁切。缺失的内容会被重建。 | 可以，在服务器停止时整个删除 | 否（带有 `CACHEDIR.TAG`） |
| `work/` | 进行中的上传和写入。 | 否 | 否 |
| `quarantine/` | 失败的上传，以及启动或重新打开资源库时无法归位的内容。 | 只能在恢复清单中删除 | 是 |
| `logs/` | 按大小轮转的操作日志和错误日志。 | 可以 | 可选 |

`.lumilio/` 下的其他内容（例如更早或更新的版本写入的文件夹）会原样保留，并显示为未知内容。Lumilio 从不删除它们。

## 资产 sidecar

每个带有评分、喜欢或你添加的标签的文件，都会在 `.lumilio/user/assets/<它的路径>.json` 有一个小 JSON 文件，例如 `trips/beach.jpg` 对应 `.lumilio/user/assets/trips/beach.jpg.json`。你修改这些信息后，Lumilio 会很快写入它，并绑定到该文件的确切字节。它跟随文件：在资源库内移动或重命名文件时 sidecar 随之移动；回收站中的文件保留 sidecar，直到清空回收站；缺失的文件也保留它，以防文件回来。永久删除文件或将其作为缺失项移除时，其 sidecar 也会被移除。Lumen 建议的标签不包含在内。

由于 sidecar 保存在资源库中，只要目录再次遇到这个文件夹，评分、喜欢和标签就会恢复：目录丢失后、在另一个安装中打开资源库时、初始化接管主资源库时，以及把副本作为独立资源库添加时。sidecar 只对写入时对应字节的文件生效。相册、人物、事件和分享链接不在文件夹中；请为它们保留数据库备份。

当文件的 sidecar 无法写入时，它的评分、喜欢和标签只保存在目录中：sidecar 路径中某个名称超过 255 字节，或 sidecar 路径已被其他内容占用。Lumilio 从不移除挡路的内容。

## Lumilio 自动执行的操作

- **每次启动时**，Lumilio 会重建上表中缺失的目录。中断的运行留在 `work/` 中的内容会移到 `quarantine/recovery/`，并标为未完成的上传，或者对于正在保存的 sidecar 或编辑，标为中断的写入；仍在等待导入的上传和浏览器可以续传的上传除外。不会删除任何内容。移动的文件会出现在“存储”页该资源库的**恢复清单**中，你可以逐项导出或删除。
- **运行期间**，没有任何操作会完成的上传在闲置一小时后被移除；无法拼合的上传则移到 `quarantine/uploads/`。
- **缓存**会清理不再被任何资产引用的文件。
- **日志**在 50 MB 时轮转，最多保留五个压缩副本，保存 14 天。

## 备份

备份整个资源库文件夹；如需节省空间，可以排除 `.lumilio/cache/` 和 `.lumilio/work/`。支持 `CACHEDIR.TAG` 的备份工具会自动跳过 `cache/`。不要在服务器运行时只把 `.lumilio/` 的一部分恢复回去。

不要把文件移入 `.lumilio/`，也不要手工编辑其中的文件。
