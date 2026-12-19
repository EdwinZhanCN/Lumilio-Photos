---
title: "HTTPS 与网络访问"
description: "在仅本机、可信局域网与 HTTPS 域名之间选择访问方式，并支持通行密钥。"
page_id: "admin/https"
audience: "管理员"
platform: "Server"
---

<!--
code-evidence:
- server/internal/httpapi/origin.go
- server/internal/config/profiles.go
- deploy/compose/compose.yml
-->

# HTTPS 与网络访问

Lumilio 的监听端口只提供 HTTP。HTTP 会在网络中暴露密码、TOTP、会话和媒体请求：只在 `localhost` 或完全可信、受控的局域网中使用 HTTP；长期远程访问应通过 HTTPS 反向代理。

## 可信局域网

Docker 默认使用 docker-http 配置，在主机的 `:6680` 上监听，访问地址是 `http://<主机 IP>:6680`。这不提供加密，浏览器会显示相应风险。不要把“只在家里”自动等同于可信。

## HTTPS 域名（Caddy）

`compose.yml` 的 `caddy` profile 在主机上运行 Caddy，由它占用 80/443 并自动申请证书；同时让 Lumilio 改用 docker-caddy 配置，只在 `127.0.0.1:6680` 上监听，并只信任这个本机代理传来的转发信息：

```bash
LUMILIO_CONFIG=/app/config/docker-caddy.toml LUMILIO_DOMAIN=photos.example.com \
  docker compose --profile caddy up -d --wait
```

启动前确认域名的 DNS 指向这台主机，并且外部只开放 80/443。

## 使用已有的反向代理

已有的反向代理可以直接转发到 `127.0.0.1:6680`，同样配合 docker-caddy 配置使用。代理必须删除客户端自带的 `Forwarded` 头，并自己设置 `X-Forwarded-Proto`、`X-Forwarded-Host` 和 `X-Forwarded-For`。以下片段只作参考，请替换域名和证书路径。

Caddy：

```caddyfile
photos.example.com {
	reverse_proxy 127.0.0.1:6680 {
		header_up -Forwarded
		header_up X-Forwarded-Proto https
		header_up X-Forwarded-Host {host}
		header_up X-Forwarded-For {remote_host}
	}
}
```

nginx：

```nginx
server {
    listen 443 ssl;
    server_name photos.example.com;

    ssl_certificate /etc/nginx/tls/fullchain.pem;
    ssl_certificate_key /etc/nginx/tls/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:6680;
        proxy_set_header Forwarded "";
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto https;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header X-Forwarded-For $remote_addr;
    }
}
```

Traefik（文件提供者的动态配置；静态配置中定义 `websecure` 入口和名为 `letsencrypt` 的证书解析器）：

```yaml
http:
    routers:
        lumilio:
            rule: Host(`photos.example.com`)
            entryPoints: [websecure]
            service: lumilio
            middlewares: [lumilio-forwarded]
            tls:
                certResolver: letsencrypt
    middlewares:
        lumilio-forwarded:
            headers:
                customRequestHeaders:
                    Forwarded: ""
    services:
        lumilio:
            loadBalancer:
                servers:
                    - url: http://127.0.0.1:6680
```

## 通行密钥

通行密钥只能在安全来源上使用：`http://localhost:<端口>` 或 HTTPS 域名。远程访问请使用 HTTPS 域名；裸 IP 即使有证书也会被来源校验拒绝。
