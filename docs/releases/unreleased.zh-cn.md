# 流明集 Lumilio Photos（未发布）

自上一个版本以来的变化。下一个版本打标签时，本文件会改名为该标签，标题写明版本号。

## 新增

暂无。

## 修复

- **不含原图的分享链接不再通过 ZIP 交出原图。** 在**允许下载**打开、**包含原图**关闭时，把分享链接下载为 ZIP 会得到全分辨率原图及其元数据。现在只有两个开关都打开的分享链接才会交出原图；这样的链接不提供下载。

## 已知问题

暂无。

## 升级

- **在你自己的 HTTPS 反向代理之后运行时，需要把代理列为受信任。** Server 现在只相信 `server.proxy.trusted_cidrs` 中列出的代理所转发的主机、协议和客户端地址（`Forwarded` 与 `X-Forwarded-*`），其他来源发送的这些头会被忽略。位于自建 HTTPS 反向代理之后的 `docker-http` 部署必须列出该代理，否则登录会被拒绝（“此浏览器来源不受信任。”）：用 `lumilio-server config init --profile docker-http --trusted-proxy <代理地址或 CIDR>` 重新生成配置，或把该地址加入 `server.toml` 的 `server.proxy.trusted_cidrs`，然后重启 Server。Server 日志会写出发送了被忽略的头的地址。使用 `docker-caddy` 或自带 Caddy 配置（`--profile caddy`）的部署，以及通过普通 HTTP 访问的部署，无需改动。
