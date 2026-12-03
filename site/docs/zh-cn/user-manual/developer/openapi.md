---
title: "OpenAPI 与 API 文档"
description: "契约由 Huma 从 Go 请求与响应类型生成，避免手工维护漂移。"
page_id: "developer/openapi"
audience: "开发者"
platform: "Desktop、Server"
baseline_commit: "e5a8c882df3fd5d8720e811329f58251f7abeb0d"
last_verified: "2026-12-03"
verification_status: "verified"
---

<!--
code-evidence:
- taskfile.yml
- server/taskfile.yml
- server/internal/api/httpx/operation.go
- server/internal/api/httpx/api.go
- server/internal/api/operations.go
- server/internal/api/openapi.go
- server/tools/openapi/main.go
- server/tools/openapi/diff.go
- web/src/lib/http-commons/schema.d.ts
-->

# OpenAPI 与 API 文档

每个 API 操作都是 Huma 操作，其 Go 请求与响应类型就是契约。传输层位于 `server/internal/api/<能力>` 包，通过 `httpx.Register` 注册：

```go
httpx.Register(api, httpx.Operation{
	Method:   http.MethodGet,
	Path:     "/api/v1/albums/{id}",
	Summary:  "Get album by ID",
	Tags:     []string{"albums"},
	Guards:   []httpx.Guard{httpx.Auth, httpx.Initialized},
	Problems: []httpx.Problem{{Status: http.StatusNotFound, Description: "Album not found"}},
}, handler)
```

- `Path` 使用 `{param}` 形式的完整路径；`Guards` 按运行顺序列出，含 `Auth` 的操作在文档中声明 `BearerAuth`。
- 错误响应只声明状态码与说明，导出时统一为 RFC 9457 Problem（`application/problem+json`）。
- 请求校验使用 Huma 执行的 schema 标签：`minLength:"1"`、`minimum`/`maximum`、`enum`、`default`、`format`。Gin 的 `binding` 标签不会执行。没有 `omitempty` 的字段是必填；允许缺省时加 `required:"false"`。

修改请求、响应、状态或路由后运行：

```bash
task dto
```

该任务先运行 `go run ./tools/openapi export`：在不触碰任何依赖的情况下注册全部操作，把 Server 实际提供的文档写入 `server/docs/swagger.yaml` 与 `swagger.json`；随后生成 Web TypeScript 类型（`schema.d.ts`）和站点 API 文档。Schema 以 Go 类型名命名（不带包名），同名的两个类型会让导出失败。

提交前在 `server/` 下运行契约对比，并把输出写进 PR 描述：

```bash
go run ./tools/openapi diff --base origin/dev
```

运行中的 Server 在 `/api/openapi.json`（以及 `.yaml`、OpenAPI 3.0 版本 `-3.0.json`）提供同一份实时文档，在 `/api/docs` 提供 Swagger UI。两者与原先的 `/swagger` 一样公开访问，不需要登录，也不受初始化状态限制；Swagger UI 的页面脚本从 unpkg 加载。

前端不应通过强制类型断言掩盖契约漂移；先检查后端响应类型、`httpx.Operation` 和生成的 schema。

公共 API 的存在必须与路由实际注册一致。资源库重命名仍未开放；安全移除路由只清理流明集目录和应用私有状态，并明确保留磁盘文件，不能把它描述成物理删除。
