<div align="center">

# doubao2api

**将豆包客户端「工作模式」的 `/chat/completion` 协议封装为 OpenAI Chat / Responses & Anthropic 兼容网关**  
原生支持多模态看图、通用工具调用 / MCP 桥接、优先级号池、独立代理、每日签到与现代化管理面板

[![CI](https://github.com/yyydsz/doubao2api/actions/workflows/ci.yml/badge.svg?style=flat-square)](https://github.com/yyydsz/doubao2api/actions/workflows/ci.yml)
[![Docker](https://github.com/yyydsz/doubao2api/actions/workflows/docker.yml/badge.svg?style=flat-square)](https://github.com/yyydsz/doubao2api/actions/workflows/docker.yml)
![Go Version](https://img.shields.io/badge/Go-1.22%2B-00ADD8?style=flat-square&logo=go&logoColor=white)
![Zero Go Deps](https://img.shields.io/badge/Go_依赖-零第三方依赖-10b981?style=flat-square)
![Protocols](https://img.shields.io/badge/协议-OpenAI_%7C_Responses_%7C_Anthropic-0f172a?style=flat-square)
![Panel](https://img.shields.io/badge/面板-FastAPI_%2B_单页前端-009688?style=flat-square&logo=fastapi&logoColor=white)
![MCP](https://img.shields.io/badge/MCP-内置_JSON--RPC_2.0-6366f1?style=flat-square)
![License](https://img.shields.io/badge/License-MIT-3b82f6?style=flat-square)

<br>

[协议矩阵](#-协议支持矩阵) · [核心特性](#-核心特性) · [架构总览](#-架构总览) · [快速开始](#-快速开始) · [接口文档](#-接口文档) · [模型清单](#-工作模式可用模型) · [工具调用与 MCP](#-工具调用与-mcp-接入) · [协议要点](#-协议要点实测) · [常见问题](#-常见问题)

</div>

---

## 📊 协议支持矩阵

| 端点 | 流式 SSE | 思考过程 / 强度档位 | 多模态看图 (Vision) | 客户端 Tools / MCP | `max_tokens` 控制 | 估算 Usage |
|---|:---:|:---:|:---:|:---:|:---:|:---:|
| `POST /v1/chat/completions` | ✅ | ✅ `reasoning_content` / `<think>` | ✅ `image_url`（Data URI / URL） | ✅ `tool_calls` | ✅ `max_tokens` / `max_completion_tokens` | ✅ `include_usage` |
| `POST /v1/responses`（兼容 `/responses`） | ✅ | ✅ `reasoning` summary | ✅ `input_image` | ✅ `function_call` | ✅ `max_output_tokens` | ✅ `usage` |
| `POST /v1/messages` | ✅ | ✅ `thinking` block | ✅ `image`（base64 / URL） | ✅ `tool_use` | ✅ `max_tokens` | ✅ `usage` |

---

## ✨ 核心特性

### 网关协议与推理（单二进制 Go，零第三方依赖）
- **三协议统一适配**：同时兼容 OpenAI Chat Completions、OpenAI Responses API（可直接对接 Codex CLI / sub2api）与 Anthropic Messages API（可直接对接 Claude Code / Cherry Studio / DSH Go），上游断流或提前 EOF 时在流内明确下发 `error` / `response.failed` 事件。
- **通用工具调用桥接**：三大协议均支持客户端 `tools` 与 `tool_choice`（`auto` / `none` / `required` / 指定工具名）。通过 `ToolStreamFilter` 零延迟拦截 `<doubao_tool_call>` 块并转换为原生 `tool_calls` / `function_call` / `tool_use`；内置多层畸形 JSON 自动修复（**流式截断补全**、**字符串内未转义双引号**、**对象悬空键剥离**、非法转义/真实换行修复与双重转义解包），极端不可修复时**绝不将原始 XML 泄漏到正文**，改为下发安全提示并清理粘性会话。
- **多模态看图（Vision）**：支持 OpenAI `image_url`、Anthropic `image`（base64 / URL）与 Responses `input_image`，单次最多 10 张、单张上限 15MB。远程图片下载走拨号级公网 IP 校验（防 SSRF 与 DNS Rebinding），自动经豆包 ImageX 上传并按账号复用会话。
- **23 个工作模式模型 + 思考后缀**：内置同步自豆包 12 月页面的 23 个工作模式模型（含豆包 2.2 Turbo、DeepSeek V4.1 Flash、Kimi K3.2 Flash、Qwen 4 Max、GLM 5.4、MiniMax M4、MiMo V2.6、Step 5 及 `auto-tier-*` 三档），自动按模型下发 `memory_profile` 与 256k / 300k 上下文窗口；支持 `reasoning_effort` 与免配置模型名后缀（`-thinking` / `-think` / `-no-think` / `-nothink` / `-auto` / `-low` / `-medium` / `-high` / `-xhigh` / `-max`）。
- **思考与正文分离 + 多轮复用**：`CHUNK_DELTA.text` → 正文，`block_type=10040` → 思考过程，`SSE_REPLY_END.brief` 兜底（纯工具调用不泄漏 `brief`）；自动提取 `SSE_ACK` 的 `conversation_id` / `section_id` 实现会话复用，换号时自动压平历史重建会话。
- **内置 MCP Server**：暴露 `/mcp`（Streamable HTTP / JSON-RPC 2.0），默认仅限本机回环访问，支持 `mcp.token` / `DOUBAO2API_MCP_TOKEN` 鉴权与执行超时控制。

### 高可用号池与网络
- **优先级与智能调度**：支持按账号配置 `priority`（数字越小越优先）、会话粘性（Sticky TTL）、在途请求数均衡、大请求滑动窗口预算；限流（429）自动冷却、鉴权失效（401/403）自动停用；号池状态持久化至 `pool_state.json`，重启不丢失冷却与停用状态。
- **额度感知与故障转移**：流首包嗅探「额度已用完」话术并经官方额度接口二次核实后自动换号；遇到上游偶发 `502`/`503`/`504` 时自动收紧历史预算并退避重试。
- **全局 & 单账号独立代理**：支持 `http://`、`https://`、`socks5://`、`socks5h://`，可为每个账号绑定独立家宽代理，面板内置出口 IP 与豆包 Passport 连通性测试。
- **密钥隔离与配置热重载**：`/v1/*` 强制校验 API Key（支持 `Authorization: Bearer` / `x-api-key`），会话状态按密钥 ID 隔离；支持 `/admin/reload`（账号）与 `/admin/reload-models`（不可变快照无锁原子切换模型配置）。
- **每日自动签到 & 保活**：定时调用豆包签到接口（自动识别并保护网页版 Cookie `aid=497858`，避免触发 `710010702`），实时汇总剩余额度；上游静默超阈值自动下发 SSE `: ping` 心跳。

### 现代管理面板（FastAPI + 零构建单页前端，8 个页签）
支持**深色 / 浅色一键切换**与**移动端抽屉导航**，无需 Node.js 即可运行：

| 页签 | 核心能力 |
|---|---|
| **概览** | 网关在线状态、号池健康度、剩余额度及分组明细、今日消耗、请求数与平均延迟 |
| **账号管理** | 手动导入 Cookie（自动剔除 `Cookie:` 前缀并探测桌面版 `582478` / 网页版 `497858`）、单号优先级与独立代理、单号连通性测试、热更新 Cookie、搜索筛选、启停与删除 |
| **号池与签到** | 实时查看号池状态（在线 / 冷却 / 停用、失败次数、在途数）+ 每日签到记录 + 全部 / 单号立即签到 |
| **密钥与用量** | 签发 / 显隐 / 复制 / 删除密钥，分密钥 Token 用量统计（近 1 / 7 / 30 天 + 今日） |
| **模型清单** | **一键同步豆包上游最新模型**（兼容 `modeModelMenu` / `modeSelectData`），展示模型名、豆包 key、`item_id`、上下文、倍率标签与思考强度档位，支持单模型启停（API 即时隐藏）与连通性测试 |
| **请求日志** | 网关内存 + 历史 SQLite 合并，展示实际调度账号链（含换号与重试原因）、状态筛选、关键字搜索与完整报错详情 |
| **对话测试台** | 模型与思考强度切换、流式逐字渲染、可折叠思考过程、安全 Markdown / 代码块复制、中断生成 |
| **设置与接入** | 全局代理配置与测速、只读运行配置总览，内置 Python SDK / Anthropic / cURL 一键复制接入代码 |

---

## 🏗 架构总览

```mermaid
flowchart LR
    Clients["客户端 (OpenAI / Codex CLI / Claude Code / Cherry Studio)"] -->|"/v1/chat/completions · /v1/responses · /v1/messages"| GW["doubao2api Go 网关 (:8850)"]
    Panel["FastAPI 管理面板 (:8860)"] -->|"/admin/* (回环或 Admin Token)"| GW
    Panel -.->|"同步模型 / 写入 accounts.json & config.json"| GW
    GW -->|"多模态上传 · ImageX"| Img["Doubao ImageX"]
    GW -->|"优先级号池 · 独立代理 · 畸形工具调用修复"| Doubao["豆包工作模式 (/chat/completion)"]
    IDE["IDE / 豆包个人 Connector"] -.->|"/mcp (回环或 mcp.token)"| MCP["内置 MCP Server (Bash / Read / Write / List)"]
    MCP --- GW
```

---

## 🚀 快速开始

### 方式一：Docker Compose 一键部署（推荐）

默认使用 GitHub Packages（GHCR）多架构预编译镜像（`linux/amd64`、`linux/arm64`），无需克隆源码即可启动。网关与面板默认仅绑定宿主机 `127.0.0.1`，必须显式配置强随机 `DOUBAO2API_ADMIN_TOKEN` 和 `PANEL_AUTH`；若 `./data/config.json` 尚不存在，容器首次启动会自动生成默认配置并**清空 `api_keys`**：

```bash
mkdir -p data
export DOUBAO2API_ADMIN_TOKEN="$(openssl rand -hex 24)"
export PANEL_AUTH="admin:your-strong-password"
docker compose up -d
```

如需从本地源码现场构建镜像，请使用 `docker-compose.build.yml`：

```bash
docker compose -f docker-compose.build.yml up -d --build
```

启动后打开 `http://127.0.0.1:8860` → 「**账号管理**」导入 Cookie → 「**密钥与用量**」生成客户端 Key → 即可调用 `/v1/*` 接口。

> [!TIP]
> 仓库已配置 GitHub Actions 自动构建并推送双端多架构镜像（可用环境变量 `DOUBAO2API_IMAGE`、`DOUBAO2API_PANEL_IMAGE` 指定版本标签）：
> - 网关镜像：`ghcr.io/yyydsz/doubao2api:latest`
> - 面板镜像：`ghcr.io/yyydsz/doubao2api-panel:latest`
>
> 推送 `main` 分支或正式 `v*` 标签（如 `v0.1.0`，排除预发布标签）时会自动构建、执行空目录 Compose 联调冒烟并更新 `latest`；若 Fork 仓库首次发布后匿名拉取返回 401/403，请在 GitHub Packages 中将两个包设为 Public，或改用 `docker-compose.build.yml` 本地构建。

> [!IMPORTANT]
> 如需将网关暴露到宿主机非回环网卡，请先在面板创建业务密钥，再设置 `GATEWAY_BIND=0.0.0.0`。管理面板建议保持 `PANEL_BIND=127.0.0.1`，通过 SSH 隧道或 HTTPS 反向代理访问。

### 方式二：Windows x64 预编译版

从 [GitHub Releases](https://github.com/yyydsz/doubao2api/releases) 下载 `doubao2api-windows-amd64.zip` 与 `.sha256` 校验文件（可用 PowerShell `Get-FileHash` 核对），解压后运行：

```powershell
Copy-Item config.example.json config.json
# 编辑 config.json，配置豆包账号及自定义 api_keys（或留空后在面板生成）
.\doubao2api.exe -config config.json
```

> [!NOTE]
> 预编译包仅含网关与示例配置；需要管理面板时，按下方「启动管理面板」步骤安装 Python 依赖即可。维护者推送 `v` 开头的数字版本标签（如 `v0.1.0`）时，Actions 会自动打包发布。

### 方式三：源码编译与手动部署

#### 1. 编译并启动网关（Go 1.22+，零第三方依赖）

```bash
git clone https://github.com/yyydsz/doubao2api.git
cd doubao2api
go build -trimpath -o doubao2api ./cmd/server
cp config.example.json config.json
./doubao2api -config config.json
```

<details>
<summary>点击展开 <code>config.json</code> 核心配置示例</summary>

```jsonc
{
  "listen": "0.0.0.0:8850",
  "admin_token": "",                      // 跨主机访问 /admin/* 必填；也可设环境变量 DOUBAO2API_ADMIN_TOKEN
  "api_keys": [],                         // 留空：面板「密钥与用量」页生成并写入 keys.json
  "reasoning_mode": "reasoning_content",  // 可选 "think_tag" 输出 <think>...</think>
  "cors": {
    "enabled": true,
    "allow_origins": ["*"]
  },
  "upstream": {
    "chat_url": "https://www.doubao.com/chat/completion",
    "heartbeat_seconds": 15,
    "flatten_history": true,
    "proxy": "",                          // 可选：全局代理 http:// | https:// | socks5:// | socks5h://
    "query": {
      "pc_version": "2.32.6",
      "runtime_version": "3.42.0"
    }
  },
  "accounts": [],                         // 留空：启动后由面板写入 accounts.json（支持单号 proxy 与 priority）
  "default_model": "deepseek-v4-flash",
  "models": [
    "auto", "auto-tier-fast", "auto-tier-balance", "auto-tier-ultra",
    "doubao-2.2-turbo", "deepseek-v4-flash", "doubao-2.1-lite", "doubao-2.1-pro",
    "kimi-k3.2-flash", "kimi-k3.1-pro-fast", "kimi-k3.1-pro",
    "qwen-4-max", "glm-5.4", "deepseek-v4-pro",
    "glm-5.3", "glm-5.3-flash", "qwen-3.8-max", "qwen-3.8-flash",
    "minimax-m4", "minimax-m4-fast", "mimo-v2.6-pro", "mimo-v2.6-flash", "step-5"
  ],
  "model_aliases": {
    "doubao": "person-deepseek-v4-1-flash-261017",
    "deepseek": "person-deepseek-v4-1-flash-261017",
    "deepseek-v4-flash": "person-deepseek-v4-1-flash-261017",
    "doubao-2.2-turbo": "seed-2-2-preview",
    "kimi-k3.2-flash": "person-kimi-k3-2-flash"
    // 完整 23 个模型映射与 model_params 见 config.example.json
  },
  "work_mode": {
    "enabled": true,
    "bot_id": "7338286299411103781",
    "mode_id": "3",
    "reasoning_effort": "4",
    "workspace": ""                       // Read/Write/List 根目录；Bash 仅以此为起始工作目录
  },
  "agent_bridge": {
    "enabled": true                       // 默认开启；当请求携带客户端 tools 时自动切换通用工具桥接
  },
  "mcp": {
    "token": "",                          // 留空仅回环可访问；也可设环境变量 DOUBAO2API_MCP_TOKEN
    "allow_public": false,
    "exec_timeout_seconds": 30
  },
  "checkin": {
    "enabled": true,
    "hour": 9,
    "scene": "pc_incentive_task_mvp_v3"
  }
}
```

</details>

#### 2. 启动管理面板（Python 3.10+）

```bash
cd manager
python3 -m venv venv
./venv/bin/pip install fastapi "uvicorn[standard]"

GW_BASE=http://127.0.0.1:8850 PANEL_AUTH=admin:yourpass \
  ./venv/bin/uvicorn app.main:app --host 0.0.0.0 --port 8860
```

> [!TIP]
> 面板与网关同机部署时仅需配置 `GW_BASE`（无需手动设置 `GW_KEY`），测试台会自动复用现有密钥或创建 `panel` 服务密钥。

### 客户端接入示例

#### OpenAI Chat Completions（含 Vision 看图）

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://127.0.0.1:8850/v1",
    api_key="sk-xxxxxxxx",  # 在面板「密钥与用量」页生成
)
resp = client.chat.completions.create(
    model="deepseek-v4-flash",
    messages=[
        {
            "role": "user",
            "content": [
                {"type": "text", "text": "用一句话描述这张图片"},
                {"type": "image_url", "image_url": {"url": "https://example.com/demo.png"}},
            ],
        }
    ],
)
print(resp.choices[0].message.content)
```

#### OpenAI Responses API（Codex CLI 等）

```bash
curl http://127.0.0.1:8850/v1/responses \
  -H "Authorization: Bearer sk-xxxxxxxx" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "kimi-k3.1-pro",
    "input": "你好，介绍一下你自己"
  }'
```

#### Anthropic Messages API（Claude Code 等）

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:8850
export ANTHROPIC_AUTH_TOKEN=sk-xxxxxxxx

curl http://127.0.0.1:8850/v1/messages \
  -H "x-api-key: sk-xxxxxxxx" \
  -H "anthropic-version: 2023-06-01" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "deepseek-v4-flash-high",
    "max_tokens": 1024,
    "messages": [{"role": "user", "content": "你好"}]
  }'
```

---

## 📡 接口文档

### 业务与健康检查接口

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `POST` | `/v1/chat/completions` | API Key | OpenAI 兼容对话（流式 / 非流式 / 看图 / `tool_calls` / `include_usage`） |
| `POST` | `/v1/responses`（兼容 `/responses`） | API Key | OpenAI Responses API（流式 SSE / 非流式 / `input_image` / `function_call`） |
| `POST` | `/v1/messages` | API Key / `x-api-key` | Anthropic Messages API（流式 / 非流式 / `thinking` / 看图 / `tool_use`） |
| `GET` | `/v1/models` | API Key | 模型清单（含 `context_length` / `max_tokens`，自动过滤停用模型） |
| `GET` | `/v1/models/{id}` | API Key | 单模型详情 |
| `GET` | `/status` | API Key | 号池状态概览 |
| `GET` | `/healthz` | 无 | 网关健康检查与运行时长 |

### 管理接口（`/admin/*`）

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/admin/status` | 号池实时健康状态 |
| `GET` | `/admin/models` | 模型管理元数据（`model_item_key` / `item_id` / 窗口 / 倍率 / 思考强度 / 启停） |
| `POST` | `/admin/reload-models` | 从 `config.json` 原子热重载模型清单、别名与参数快照 |
| `GET` | `/admin/accounts` | 号池账号列表（含优先级与脱敏代理，不下发 Cookie） |
| `POST` | `/admin/reload` | 从 `accounts.json` 热加载账号（增删改、优先级与代理同步、Cookie 变更自动复活） |
| `POST` | `/admin/cookie` | 单账号 Cookie 热更新 |
| `POST` | `/admin/accounts/enable` | 手动恢复停用或冷却中的账号 |
| `POST` | `/admin/accounts/test` | 指定单个账号发起连通性对话测试 |
| `DELETE` | `/admin/accounts?name=` | 将指定账号移出号池 |
| `GET` / `POST` | `/admin/proxy` | 查询 / 热更新全局上游代理 |
| `GET` | `/admin/quota` | 查询账号剩余额度与分组明细 |
| `GET` / `POST` / `DELETE` | `/admin/keys` | 密钥列表 / 创建 / 删除 |
| `GET` | `/admin/usage?days=7` | 按密钥聚合近 N 天与当日估算用量 |
| `GET` | `/admin/logs` | 查询最近请求日志（含调度账号链与错误信息） |
| `POST` / `GET` | `/admin/checkin` | 立即触发签到 / 查询最近签到状态 |
| `POST` / `GET` | `/admin/accounts/qr` | 扫码会话接口（受上游风控限制，面板已隐藏） |

### 内置 MCP 接口

| 方法 | 路径 | 访问控制 | 说明 |
|---|---|---|---|
| `POST` | `/mcp` | 默认仅回环；配置 `mcp.token` 后强制令牌鉴权 | Streamable HTTP / JSON-RPC 2.0 MCP Server（`GET /mcp` 仅返回空占位响应，不支持传统 SSE 握手） |

> [!NOTE]
> - `/admin/*` 在配置 `admin_token`（或环境变量 `DOUBAO2API_ADMIN_TOKEN`）时对所有来源（含回环）强制校验令牌；未配置时仅允许无代理转发头的直连本机回环访问。
> - `/v1/*` 必须携带有效密钥；未创建任何密钥时会返回 `no_keys` 提示。若误将面板端口（`8860`）当网关端口调用 `/v1/*`，面板会给出明确指引。

---

## 🤖 工作模式可用模型

豆包工作模式参数：`agent_mode=1`、`mode_id=3`（工作任务）。以下清单同步自豆包 `/chat/` SSR 的 `modeModelMenu`（兼容旧版 `modeSelectData` 与直连 `menu_item_list`），也可在管理面板「**模型清单**」页点击「**同步上游支持的模型**」一键更新：

| 对外模型名 | 豆包 `model_item_key` | `item_id` | 上下文窗口 | `memory_profile` | 倍率 / 标签 | 备注 |
|---|---|---:|---:|---|---|---|
| `auto` | `auto_tier_auto` | `10002` | 256,000 | `256k` | — | 自动档 |
| `auto-tier-fast` | `auto_tier_fast` | `10002` | 256,000 | `256k` | `0.01x` | 较快 |
| `auto-tier-balance` | `auto_tier_balance` | `10002` | 256,000 | `256k` | `0.25x` | 均衡 |
| `auto-tier-ultra` | `auto_tier_ultra` | `10002` | 256,000 | `256k` | `0.50x` | 深度 |
| `doubao-2.2-turbo` | `seed-2-2-preview` | `10001` | 256,000 | `256k` | `0.05x · 限时优惠` | 新增 |
| `deepseek-v4-flash` | `person-deepseek-v4-1-flash-261017` | `10001` | 300,000 | `300k_230` | `0.01x · 1214 更新` | **默认** |
| `doubao-2.1-lite` | `seed-lite-7b` | `10001` | 256,000 | `256k` | `0.01x · 限时优惠` | 可用 |
| `doubao-2.1-pro` | `seed-pro-60b` | `10001` | 256,000 | `256k` | `即将下线` | 上游提示即将下线 |
| `kimi-k3.2-flash` | `person-kimi-k3-2-flash` | `10001` | 300,000 | `300k_230` | `0.08x · 新上线` | 新增 |
| `kimi-k3.1-pro-fast` | `person-kimi-k3-1-pro-highspeed-261111` | `10001` | 300,000 | `300k_230` | `1.44x` | 可用 |
| `kimi-k3.1-pro` | `person-kimi-k3-1-pro-261111` | `10001` | 300,000 | `300k_230` | `0.95x` | 可用 |
| `qwen-4-max` | `person-qwen4-max` | `10001` | 300,000 | `300k_230` | `0.47x` | 新增 |
| `glm-5.4` | `person-glm-5-4` | `10001` | 300,000 | `300k_230` | `0.80x` | 新增 |
| `deepseek-v4-pro` | `person-deepseek-v4-pro-ga-260813` | `10001` | 300,000 | `300k_230` | `0.46x` | 可用 |
| `glm-5.3` | `person-glm-5-3-261111` | `10001` | 300,000 | `300k_230` | `0.80x` | 视账号档位 |
| `glm-5.3-flash` | `person-glm-5-3-flash-261111` | `10001` | 300,000 | `300k_230` | `0.08x` | 视账号档位 |
| `qwen-3.8-max` | `person-qwen3-8-max` | `10001` | 300,000 | `300k_230` | `0.74x` | 新增 |
| `qwen-3.8-flash` | `person-qwen3-8-flash` | `10001` | 300,000 | `300k_230` | `0.05x` | 新增 |
| `minimax-m4` | `person-minimax-m4` | `10001` | 300,000 | `300k_230` | `0.38x` | 新增 |
| `minimax-m4-fast` | `person-minimax-m4-highspeed` | `10001` | 300,000 | `300k_230` | `0.76x` | 新增 |
| `mimo-v2.6-pro` | `person-mimo-v2-6-pro` | `10001` | 300,000 | `300k_230` | `0.07x` | 新增 |
| `mimo-v2.6-flash` | `person-mimo-v2-6-flash` | `10001` | 300,000 | `300k_230` | `0.03x` | 新增 |
| `step-5` | `person-step-5` | `10001` | 300,000 | `300k_230` | `0.38x` | 新增 |

- **兼容别名**：`doubao`、`deepseek` → `person-deepseek-v4-1-flash-261017`。
- **窗口与同步机制**：300k 为当前档位上限（豆包 2.1 / 2.2 系列为 256k）；`manager/app/model_sync.py` 会依次解析 `modeModelMenu`（优先 `config.menuConfV2` 获取 `multiplier` 倍率并合并 `config.modeSelectConfig`）、旧版 `modeSelectData` 与直连 `menu_item_list`，遇到 SSR 偶发未水合会自动重试。

### 免配置模型后缀修饰符

在任意已知模型名后附加后缀即可动态控制思考强度与输出格式（网关会自动匹配该模型支持的最近档位）：

| 后缀 | 豆包档位码 | 行为 |
|---|---|---|
| `-thinking` / `-think` | `5`（高） | 强制以 `<think>...</think>` 标签包裹思考过程 |
| `-no-think` / `-nothink` | `0` | 关闭思考过程 |
| `-auto` | `8` | 自动档 |
| `-low` / `-medium` / `-high` / `-xhigh` / `-max` | `3` / `4` / `5` / `6` / `7` | 分别对应低 / 中 / 高 / 极高 / 最高 |

> [!WARNING]
> 部分第三方或预览模型可能受账号档位或上游灰度影响返回「出了点问题，请稍后重试。」，可在面板「模型清单」页单独测试或停用（停用后 `/v1/models` 不再展示且拒绝调用）。

---

## 🔌 工具调用与 MCP 接入

完整抓包实证见 [docs/AGENT-PROTOCOL.md](docs/AGENT-PROTOCOL.md)。项目提供三条工具调用路线：

### 路线 A：通用客户端工具 / MCP 桥接（推荐，三协议开箱即用）

当客户端在 `/v1/chat/completions`、`/v1/responses` 或 `/v1/messages` 请求中传入 `tools`（且 `tool_choice` 不为 `"none"`）时，网关自动启用通用工具调用桥接（优先于 `agent_bridge`）：

1. 将客户端提供的工具（含本地工具与 `mcp__*` 工具）注入 `[API工具调用协议]` 提示词，并禁止模型误用豆包内置云端沙箱。
2. 流式通过 `ToolStreamFilter` 实时拦截 `<doubao_tool_call>...</doubao_tool_call>` 并转换为对应协议的原生事件（`tool_calls` / `function_call` / `tool_use`）。
3. **畸形 JSON 多层容错修复**（`internal/doubao/tools.go`）：
   - 流在标签内截断时自动补全闭合引号、括号与数组，剥离残缺键；
   - 基于 JSON 容器栈上下文转义字符串值内部未转义的英文双引号；
   - 自动剥离对象末尾 / 中间无值的悬空键（如 `, "能力"}` 或 `, "x": }`）；
   - 修复正则/Shell 中的非法单反斜杠、未转义换行符、尾随逗号及双重转义载荷；
   - 彻底不可修复时**静默丢弃原始 XML**、记录 `tool_call_parse_failed` 日志、清理粘性会话，仅在无其它正文输出时返回简洁提示（`MalformedToolCallNotice`），绝不将 `<doubao_tool_call>` 原文漏给客户端。

### 路线 B：内置 MCP Server（本机工具真实执行）

网关在 `internal/server/mcp.go` 内置 Streamable HTTP（JSON-RPC 2.0）MCP Server（端点：`POST /mcp`），支持 `initialize`、`notifications/initialized`、`ping`、`tools/list`、`tools/call`：

| 内置工具 | 说明 | 边界与权限说明 |
|---|---|---|
| `Bash` | 执行本机 Shell 命令（Windows 走 PowerShell，Linux/macOS 走 `/bin/sh`） | **仅将 `work_mode.workspace` 设为起始工作目录（不提供文件系统隔离）**，继承网关进程权限；受 `mcp.exec_timeout_seconds`（默认 30s）超时限制 |
| `Read` | 读取工作区内文件，返回带行号文本 | 检查传入路径是否超出 `work_mode.workspace`（防 `../` 越界，**不解析符号链接**） |
| `Write` | 覆盖或新建工作区内文件 | 同上 |
| `List` | 列出工作区内目录内容 | 同上 |

#### 1. 访问控制与鉴权配置

> [!IMPORTANT]
> `/mcp` 具备本地命令执行与文件读写能力，部署前请注意以下边界：
> - **默认策略**：未配置令牌时**仅允许本机回环地址（`127.0.0.1` / `::1`）访问**，非回环请求直接返回 `403`（JSON-RPC 错误码 `-32001`）。
> - **令牌鉴权（跨主机 / 生产推荐）**：配置 `mcp.token` 或环境变量 `DOUBAO2API_MCP_TOKEN` 后，**本机与远程均须携带相同令牌**（常量时间比对），支持 `Authorization: Bearer <token>`（推荐）、`x-api-key: <token>` 或 `?token=<token>`。
> - **权限隔离**：如需限制 `Bash` 访问范围，请以低权限用户或在容器 / 虚拟机中运行网关。`mcp.allow_public` 仅限完全隔离的内网，**严禁在公网开启**。

#### 2. 在 IDE / MCP 客户端接入

```jsonc
// 方式 1：stdio 桥接（客户端仅支持命令行启动时使用，脚本位于 scripts/mcp_stdio_bridge.py）
// 可选环境变量：MCP_HTTP_URL（默认 http://127.0.0.1:8850/mcp）、MCP_HTTP_TOKEN（与 mcp.token 一致）
{
  "mcpServers": {
    "doubao-bridge": {
      "command": "python",
      "args": ["<仓库路径>/scripts/mcp_stdio_bridge.py"],
      "env": {
        "MCP_HTTP_TOKEN": "<已配置的 mcp.token，未配置令牌时删除 env>"
      }
    }
  }
}

// 方式 2：HTTP 直连（本机回环未设令牌时可省略 headers；已设 mcp.token 或远程访问时必填）
{
  "mcpServers": {
    "doubao-bridge": {
      "url": "http://127.0.0.1:8850/mcp",
      "headers": {
        "Authorization": "Bearer <已配置的 mcp.token>"
      }
    }
  }
}
```

#### 3. 注册为豆包官方「个人 Connector」

远程接入前请务必先配置 `mcp.token` / `DOUBAO2API_MCP_TOKEN` 并使用 HTTPS：

```http
POST https://www.doubao.com/alice/office/skills/manage/connector/create_personal
Content-Type: application/json

{
  "name": "my-bridge",
  "description": "本地工具桥接",
  "mcp_config": {
    "transport_type": 1,
    "endpoint": "https://<your-https-host>/mcp?token=<mcp.token>"
  }
}
```

- `transport_type` 请使用 `1`（`STREAMABLE_HTTP`）；网关 `GET /mcp` 仅返回空响应，不支持传统 `2`（`SSE_HTTP`）握手。
- 若 Connector 支持自定义请求头，优先使用 `Authorization: Bearer <mcp.token>` 替代 URL 查询参数。
- 更新接口为 `.../connector/update_personal`，会话级启停为 `.../skills/connector/set_conversation_enabled`。

### 路线 C：`agent_bridge`（将 `cmd_call` 桥接为本地执行）

未携带客户端 `tools` 的 OpenAI 流式请求默认走 `agent_bridge`（可在 `config.json` 设 `"agent_bridge": {"enabled": false}` 关闭）：

```text
chat/completion → msg/ack 拉取 cmd_call（含重试）→ 工作区内执行 → upload_tool_call_result → msg/complete
```

> [!CAUTION]
> **注意：工作模式自带的「本地文件」实际是云端沙箱**  
> 直接让模型「在桌面新建 hello.txt」时，模型操作的是豆包云端沙箱内的影子文件，不会真实写入宿主机。需要操作宿主机真实文件或调用客户端工具时，请使用**路线 A（通用工具桥接）**或**路线 B（内置 MCP）**。

---

## 🍪 导入豆包账号（Cookie）

豆包桌面端或网页版登录后，复制请求头中的 `Cookie`（需含 `sessionid`、`sid_tt` 等字段）：

- **方式一（推荐）**：打开管理面板 → 「**账号管理**」→ 粘贴 Cookie（自动剔除 `Cookie:` 前缀、校验登录态并识别桌面版 `582478` / 网页版 `497858`），可同时设置独立代理与调度优先级，保存后立即热加载入池。
- **方式二（命令行 / 文件）**：写入 `accounts.json` 后重启网关或调用 `POST /admin/reload`：

```bash
cat > /opt/doubao2api/accounts.json <<'EOF'
{
  "accounts": [
    {
      "name": "main",
      "cookie": "sessionid=...; sid_tt=...; ttwid=...; s_v_web_id=...; odin_tt=...; passport_csrf_token=...",
      "device_id": "<设备ID>",
      "web_id": "<web_id>",
      "local_app_id": "582478",
      "proxy": "",
      "priority": 10
    }
  ]
}
EOF
curl -X POST http://127.0.0.1:8850/admin/reload -H "Authorization: Bearer $DOUBAO2API_ADMIN_TOKEN"
```

---

## 🔬 协议要点（实测）

<details>
<summary>点击展开：工作模式字段、SSE 事件顺序、额度查询与每日签到协议</summary>

### 工作模式关键字段

| 字段 | 值 |
|---|---|
| `option.agent_mode` | `1` |
| `option.conversation_mode` | `2` |
| `option.mode_id` | `"3"` |
| `option.model_config.model_item_key` / `aggregate_params.model_item_key` / `conversation_init_ext.model_item_key` | 三处需保持一致 |
| `option.sse_recv_event_options.support_chunk_delta` | `true`（开启 `CHUNK_DELTA`） |
| `option.conversation_init_ext.reasoning_effort` | `"0"`（关闭） / `"3"`（低） / `"4"`（中） / `"5"`（高） / `"6"`（极高） / `"7"`（最高） / `"8"`（自动） |

### 响应 SSE 事件顺序

```text
SSE_HEARTBEAT     {}                                  心跳
SSE_ACK           conversation_id / section_id        建会话回执
FULL_MSG_NOTIFY   用户消息入库回执
STREAM_MSG_NOTIFY 首帧壳（agent_id / model_id）
STREAM_CHUNK      patch_op[]（10000 正文 / 10040 思考 / 111 tts）
CHUNK_DELTA       {"text": "..."}                     正文增量（优先）
SSE_REPLY_END     end_type=1 时 msg_finish_attr.brief 完整答案（兜底）
```

### 额度查询

```text
POST https://www.doubao.com/alice/commerce/sale/subscription/quota/summary/
→ data.*.window_limits[].{total_amount, used_amount, used_percent}
```

> 注意：`total_amount` 是**带千分位的字符串**（如 `"1,000"`），解析前需剔除逗号。

### 每日签到

```text
POST https://www.doubao.com/alice/ug/campaign/landing/checkin
body: {"scene": "pc_incentive_task_mvp_v3"}
→ {"data":{"checked_in":true,"continuous_days":2,"idempotent":false,
           "reward_amount":200,"reward_code":"quota_grant"}}
```

- `biz_params` 若携带必须是**对象**，传字符串会返回 400。
- **网页版 Cookie（`aid=497858`）不支持接口自动签到**：网关已主动跳过以防触发 `710010702`，请在豆包电脑版手动签到；对话与看图完全正常。
- `idempotent: true` 表示当天已签，奖励不会重复发放。

</details>

---

## ⚠️ 已知限制

1. **扫码登录受上游风控限制（面板已隐藏）**：豆包服务端拒绝非官方客户端上下文的扫码确认，**请直接使用「手动导入 Cookie」**。
2. **Token 用量为估算值**：豆包 SSE 不返回 usage，网关按字符数 ÷ 1.7 折算。
3. **Headless 环境**：服务器部署建议保持 `work_mode.enable_sandbox=false`。
4. **工具调用依赖提示词遵循**：由于上游本身不暴露标准 OpenAI `tools` 参数，桥接模式通过 `<doubao_tool_call>` 协议与多层畸形 JSON 修复实现；极少数情况下模型输出完全损坏时会丢弃 XML 并返回重试提示，而非泄漏原文。
5. **免责声明**：本项目仅用于协议学习与技术研究，账号与额度风险自负。

---

## ❓ 常见问题

### Q1：测试台或客户端返回 `401` / `403` 怎么排查？

| `error.code` | 含义 | 处理方式 |
|---|---|---|
| `no_keys` | 网关尚未创建任何业务密钥 | 前往面板「密钥与用量」页生成密钥（面板测试台会自动创建 `panel` 密钥） |
| `invalid_api_key` | 密钥不存在、被删除或被停用 | 检查客户端 Key 是否与面板列表一致且已启用 |
| `admin_token_required` / `admin_local_only` | 访问 `/admin/*` 未通过鉴权 | 跨主机或经反代访问需配置 `DOUBAO2API_ADMIN_TOKEN` 并携带 `Authorization: Bearer` |

> [!NOTE]
> Cookie 失效**不会**表现为上述下游 `401`，而是上游错误（`upstream_error` / `empty_response`）或账号自动停用，重新导入 Cookie 即可自动复活。

### Q2：接入 Cline、Roo Code、Claude Code、Codex CLI、DSH Go 等工具调用客户端能用吗？

**可以。** 网关在 `/v1/chat/completions`、`/v1/responses` 与 `/v1/messages` 三条路径上均已内置通用工具调用 / MCP 桥接（含并行调用、多轮工具结果回传与畸形 JSON 修复）：

- **OpenAI 兼容客户端（DSH Go、Cline、Roo Code 等）**：指向 `http://<host>:8850/v1`，传入 `tools` 即可收到标准 `tool_calls` 与 `finish_reason: "tool_calls"`。
- **Codex CLI 等 Responses 客户端**：指向 `http://<host>:8850/v1/responses`，返回标准 `function_call` 事件流与 `response.completed`。
- **Claude Code 等 Anthropic 客户端**：指向 `http://<host>:8850/v1/messages`，返回标准 `tool_use` 块与 `stop_reason: "tool_use"`。
- 如果模型输出的工具参数有轻微语法瑕疵（截断、未转义双引号、悬空键、正则反斜杠等），网关会自动修复；修复仍失败时也不会把 `<doubao_tool_call>` 原文塞进正文。

### Q3：同步上游模型时为什么偶尔只拉到部分模型或提示未完成水合？

豆包匿名 `/chat/` SSR 偶发返回未完成水合的精简结构（无 `config`）或不同灰度节点的模型列表。面板的 `sync_upstream_models()` 已内置最多 3 次自动重试（并支持回退匿名拉取）；若单次列表有差异，稍后再点一次「同步上游支持的模型」即可。

---

## 📁 目录结构

```text
doubao2api/
├── cmd/
│   ├── server/                             # 网关启动入口（HTTP 服务与优雅关闭）
│   └── bodydump/                           # 开发调试工具：打印请求体与真实抓包对比
├── internal/
│   ├── config/                             # 配置加载（账号 / 工作模式 / 模型参数 / CORS / MCP / 号池 / 代理）
│   ├── doubao/
│   │   ├── doubao.go                       # 豆包 /chat/completion 请求体构造与 SSE 解析
│   │   ├── image.go                        # 多模态图片提取、SSRF 安全下载与 ImageX 上传
│   │   └── tools.go                        # 通用工具调用协议、ToolStreamFilter 与畸形 JSON 修复
│   ├── pool/                               # 号池调度（优先级 / 粘性 / 冷却 / 停用 / 在途均衡 / 大请求预算）
│   └── server/
│       ├── handler.go                      # OpenAI Chat Completions 入口、选号重试与 5xx 退避
│       ├── responses.go                    # OpenAI Responses API（/v1/responses）适配
│       ├── anthropic.go                    # Anthropic Messages API（/v1/messages）适配
│       ├── model_snapshot.go               # 不可变模型配置快照与后缀修饰符解析
│       ├── pool_state.go                   # 号池状态持久化（pool_state.json）
│       ├── proxy.go                        # 全局 / 单账号代理客户端池（HTTP / HTTPS / SOCKS5）
│       ├── quota.go / quota_guard.go       # 额度查询、首包额度嗅探与二次核实换号
│       ├── checkin.go                      # 每日自动签到（含网页版 Cookie 防护）
│       ├── keys.go / reqlog.go             # 多密钥分发、用量统计与请求日志
│       ├── admin.go / account_test_handler.go # 管理接口、热重载与单账号测通
│       └── agent.go / mcp.go               # agent_bridge 与内置 MCP Server
├── manager/
│   ├── Dockerfile                          # 管理面板镜像构建文件（FastAPI + Uvicorn）
│   ├── app/
│   │   ├── main.py                         # FastAPI 路由装配与会话鉴权
│   │   ├── core.py                         # SQLite / 网关客户端 / 原子配置写入与账号同步
│   │   ├── model_sync.py                   # 豆包 SSR 模型同步（modeModelMenu / modeSelectData / 兜底）
│   │   ├── proxy_util.py                   # 代理校验、隧道拨号与出口 IP 测速
│   │   ├── qr_login.py                     # Cookie 探测与扫码会话辅助
│   │   └── web/index.html                  # 零构建单页前端（8 页签，深浅色主题）
│   ├── tests/
│   │   └── test_model_sync.py              # model_sync SSR 解析与重试单元测试
│   └── app.py                              # 零依赖标准库简易版面板
├── scripts/
│   └── mcp_stdio_bridge.py                 # MCP stdio → HTTP 桥接脚本（支持 MCP_HTTP_TOKEN 鉴权）
├── docs/
│   └── AGENT-PROTOCOL.md                   # 豆包客户端 Agent（tool_local）与 MCP Connector 抓包实证
├── .github/workflows/
│   ├── ci.yml                              # CI（go vet / build / test / 配置校验 / 面板单测 / 冒烟）
│   ├── docker.yml                          # Docker 多架构镜像（amd64 / arm64）构建与 GHCR 发布
│   └── release-windows.yml                 # Windows x64 预编译包构建与 Release 发布
├── Dockerfile                              # 网关多阶段交叉编译镜像（自动初始化空 api_keys 配置）
├── docker-compose.yml                      # GHCR 预编译多架构镜像编排
├── docker-compose.build.yml                # 本地源码构建编排
└── config.example.json                     # 示例配置文件（23 个工作模式模型）
```

---

## 🙏 鸣谢

本项目的设计大量借鉴了以下优秀项目，特此致谢：

- **[ithtelab/workbuddy-manager](https://github.com/ithtelab/workbuddy-manager)** —— 号池与管理面板的整体架构、会话粘性与大请求预算的设计、面板交互形态均参考自该项目。
- **workbuddy2api** —— 上游协议适配层（OpenAI 门面 / SSE 转换 / 错误分级 / 粘性调度）的实现范式源自该项目。

---

## 📄 License

[MIT](LICENSE)
