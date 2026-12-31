"""Fetch live Doubao Work (office mode) models and reasoning levels from Doubao SSR."""
from __future__ import annotations

import http.client
import json
import os
import re
import socket
import ssl
import urllib.parse
from pathlib import Path

from . import core, proxy_util

USER_AGENT = (
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) "
    "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

KNOWN_KEY_TO_ID = {
    "9": "auto",
    "auto_tier_auto": "auto",
    "auto_tier_fast": "auto-tier-fast",
    "auto_tier_balance": "auto-tier-balance",
    "auto_tier_ultra": "auto-tier-ultra",
    "seed-2-2-preview": "doubao-2.2-turbo",
    "seed-lite-7b": "doubao-2.1-lite",
    "5": "doubao-2.1-pro",
    "seed-pro-60b": "doubao-2.1-pro",
    "person-deepseek-v4-1-flash-261017": "deepseek-v4-flash",
    "person-deepseek-v4-pro-ga-260813": "deepseek-v4-pro",
    "person-kimi-k3-2-flash": "kimi-k3.2-flash",
    "person-kimi-k3-1-pro-261111": "kimi-k3.1-pro",
    "person-kimi-k3-1-pro-highspeed-261111": "kimi-k3.1-pro-fast",
    "person-kimi-k3-261111": "kimi-k3",
    "person-glm-5-4": "glm-5.4",
    "person-glm-5-3-261111": "glm-5.3",
    "person-glm-5-3-flash-261111": "glm-5.3-flash",
    "person-qwen4-max": "qwen-4-max",
    "person-qwen3-8-max": "qwen-3.8-max",
    "person-qwen3-8-flash": "qwen-3.8-flash",
    "person-minimax-m4": "minimax-m4",
    "person-minimax-m4-highspeed": "minimax-m4-fast",
    "person-step-5": "step-5",
    "person-mimo-v2-6-pro": "mimo-v2.6-pro",
    "person-mimo-v2-6-flash": "mimo-v2.6-flash",
}

LEVEL_TO_CN = {
    8: "自动",
    3: "低",
    4: "中",
    5: "高",
    6: "极高",
    7: "最高",
}


class _IPv4HTTPSConnection(http.client.HTTPSConnection):
    def connect(self):
        infos = socket.getaddrinfo(self.host, self.port, socket.AF_INET, socket.SOCK_STREAM)
        if not infos:
            return super().connect()
        af, socktype, proto, _, sa = infos[0]
        sock = socket.socket(af, socktype, proto)
        sock.settimeout(self.timeout)
        sock.connect(sa)
        self.sock = self._context.wrap_socket(sock, server_hostname=self.host)


def _slugify(key: str, display: str) -> str:
    if key in KNOWN_KEY_TO_ID:
        return KNOWN_KEY_TO_ID[key]
    s = display.strip().lower()
    s = s.replace("豆包", "doubao").replace("高速", "fast").replace("自动", "auto")
    s = re.sub(r"[^a-z0-9.]+", "-", s).strip("-")
    if s:
        return s
    k = re.sub(r"^person-", "", key.strip().lower())
    k = re.sub(r"-\d{6}$", "", k)
    return re.sub(r"[^a-z0-9.-]+", "-", k).strip("-") or key


def _end_of_json(src: str, start: int) -> int:
    if start < 0 or start >= len(src) or src[start] not in "{[":
        return -1
    depth = 0
    quoted = False
    escaped = False
    for i in range(start, len(src)):
        c = src[i]
        if escaped:
            escaped = False
            continue
        if quoted and c == "\\":
            escaped = True
            continue
        if c == '"':
            quoted = not quoted
            continue
        if quoted:
            continue
        if c in "{[":
            depth += 1
        elif c in "}]":
            depth -= 1
            if depth == 0:
                return i + 1
    return -1


def _iter_json_values(src: str, key: str, expected_types=(dict, list)):
    needle = f'"{key}"'
    decoder = json.JSONDecoder()
    pos = 0
    n = len(src)
    while True:
        idx = src.find(needle, pos)
        if idx < 0:
            break
        pos = idx + len(needle)
        j = pos
        while j < n and src[j] in " \t\r\n":
            j += 1
        if j >= n or src[j] != ":":
            continue
        j += 1
        while j < n and src[j] in " \t\r\n":
            j += 1
        if j >= n or src[j] not in "{[":
            continue
        try:
            obj, _ = decoder.raw_decode(src, j)
        except Exception:
            continue
        if isinstance(obj, expected_types):
            yield obj


def _pick_cookie() -> str:
    conn = core.db()
    try:
        row = conn.execute("SELECT cookie FROM accounts WHERE enabled=1 ORDER BY created_at LIMIT 1").fetchone()
        if row and row["cookie"]:
            return str(row["cookie"])
    finally:
        conn.close()
    p = Path(core.ACCOUNTS_FILE)
    if p.exists():
        try:
            accs = json.loads(p.read_text(encoding="utf-8")).get("accounts") or []
            for a in accs:
                if a.get("cookie") and "REPLACE_ME" not in str(a.get("cookie")):
                    return str(a["cookie"])
        except Exception:
            pass
    return ""  # 匿名访问 /chat/ 也可拉取最新豆包工作模型清单


def _fetch_chat_html(cookie: str) -> str:
    ctx = ssl.create_default_context()
    conn = proxy_util.ProxiedIPv4HTTPSConnection("www.doubao.com", 443, timeout=20, context=ctx, proxy_url=proxy_util.get_global_proxy())
    try:
        conn.request(
            "GET",
            "/chat/",
            headers={
                "Host": "www.doubao.com",
                "User-Agent": USER_AGENT,
                **({"Cookie": cookie} if cookie else {}),
                "Accept": "text/html,application/xhtml+xml",
                "Accept-Encoding": "identity",
            },
        )
        resp = conn.getresponse()
        body = resp.read(6 * 1024 * 1024)
        if not (200 <= resp.status < 300):
            raise RuntimeError(f"请求豆包首页失败 HTTP {resp.status}")
        return body.decode("utf-8", "replace")
    finally:
        conn.close()


def _extract_ratio(v: dict) -> str:
    parts: list[str] = []
    mult = v.get("multiplier")
    mult_text = ""
    if isinstance(mult, dict):
        mult_text = str(mult.get("text") or "").strip()
    elif isinstance(mult, str):
        mult_text = mult.strip()
    if mult_text:
        parts.append(mult_text)
    for t in (v.get("tag_list") or []):
        if isinstance(t, dict):
            txt = str(t.get("text") or "").strip()
            if txt and txt not in parts:
                parts.append(txt)
    if parts:
        return " · ".join(parts)
    return str(v.get("price_desc") or v.get("price_text") or "").strip()


def _merge_model_entry(existing: dict, candidate: dict) -> dict:
    merged = dict(existing)
    if not merged.get("display") and candidate.get("display"):
        merged["display"] = candidate["display"]
    if not merged.get("item_id") and candidate.get("item_id"):
        merged["item_id"] = candidate["item_id"]
    if not merged.get("reasoning_levels") and candidate.get("reasoning_levels"):
        merged["reasoning_levels"] = candidate["reasoning_levels"]
    if not merged.get("default_effort") and candidate.get("default_effort"):
        merged["default_effort"] = candidate["default_effort"]

    old_ratio = str(merged.get("ratio") or "").strip()
    new_ratio = str(candidate.get("ratio") or "").strip()
    if not old_ratio and new_ratio:
        merged["ratio"] = new_ratio
    elif old_ratio and new_ratio and new_ratio != old_ratio:
        old_parts = [p.strip() for p in old_ratio.split("·") if p.strip()]
        for p in [x.strip() for x in new_ratio.split("·") if x.strip()]:
            if p not in old_parts:
                old_parts.append(p)
        merged["ratio"] = " · ".join(old_parts)

    old_win = str(merged.get("total_window_size") or "")
    new_win = str(candidate.get("total_window_size") or "")
    if (not old_win or old_win == "256000") and new_win and new_win != "256000":
        merged["total_window_size"] = new_win
        merged["memory_profile"] = candidate.get("memory_profile") or merged.get("memory_profile")
    elif not merged.get("memory_profile") and candidate.get("memory_profile"):
        merged["memory_profile"] = candidate["memory_profile"]
    return merged


def _collect_office_models(roots: list) -> list[dict]:
    seen_keys: dict[str, dict] = {}
    order: list[str] = []

    def walk(v, depth=0):
        if depth > 20:
            return
        if isinstance(v, list):
            for c in v:
                walk(c, depth + 1)
        elif isinstance(v, dict):
            key = v.get("model_item_key")
            modes = v.get("conversation_mode_list")
            if (
                isinstance(key, str)
                and key
                and isinstance(v.get("name"), str)
                and v.get("name")
                and isinstance(modes, list)
                and "office" in [str(x) for x in modes]
            ):
                extra = v.get("model_extra_params") or {}
                if isinstance(extra, str):
                    try:
                        extra = json.loads(extra)
                    except Exception:
                        extra = {}
                if not isinstance(extra, dict):
                    extra = {}
                eff_cfg = v.get("reasoning_effort_config") or {}
                if not isinstance(eff_cfg, dict):
                    eff_cfg = {}
                opts = eff_cfg.get("option_list") or []
                levels: list[str] = []
                for opt in opts:
                    if isinstance(opt, dict):
                        nm = str(opt.get("name") or "").strip()
                        if not nm and opt.get("level") in LEVEL_TO_CN:
                            nm = LEVEL_TO_CN[opt["level"]]
                        if nm and nm not in levels:
                            levels.append(nm)
                def_lvl = eff_cfg.get("default_level")
                default_effort = ""
                for opt in opts:
                    if isinstance(opt, dict) and opt.get("level") == def_lvl:
                        default_effort = str(opt.get("name") or LEVEL_TO_CN.get(def_lvl, "")).strip()
                        break
                if not default_effort and isinstance(def_lvl, int):
                    default_effort = LEVEL_TO_CN.get(def_lvl, "")
                ratio = _extract_ratio(v)
                win = str(extra.get("total_window_size") or v.get("total_window_size") or "256000")
                mem = str(extra.get("memory_profile") or v.get("memory_profile") or ("300k_230" if win == "300000" else "256k"))
                item_id = str(v.get("item_id") or v.get("id") or "10001")
                display = str(v["name"]).strip()
                mid = _slugify(key, display)
                entry = {
                    "id": mid,
                    "key": key,
                    "display": display,
                    "item_id": item_id,
                    "memory_profile": mem,
                    "total_window_size": win,
                    "ratio": ratio,
                    "reasoning_levels": levels,
                    "default_effort": default_effort,
                }
                if key not in seen_keys:
                    order.append(key)
                    seen_keys[key] = entry
                else:
                    seen_keys[key] = _merge_model_entry(seen_keys[key], entry)
            for c in v.values():
                if isinstance(c, (dict, list)):
                    walk(c, depth + 1)

    for root in roots:
        if root is not None:
            walk(root)
    return [seen_keys[k] for k in order]


def _parse_office_models(html: str) -> list[dict]:
    found_any_key = False

    # 1. 新版 SSR 结构：modeModelMenu.config.menuConfV2 + modeSelectConfig
    for obj in _iter_json_values(html, "modeModelMenu", (dict,)):
        found_any_key = True
        cfg = obj.get("config") if isinstance(obj.get("config"), dict) else obj
        roots = []
        if isinstance(cfg, dict):
            # 优先遍历 menuConfV2（含 multiplier 倍率信息），再用 modeSelectConfig 补齐仅在 menu_item_list 中出现的模型
            if cfg.get("menuConfV2") is not None:
                roots.append(cfg["menuConfV2"])
            if cfg.get("modeSelectConfig") is not None:
                roots.append(cfg["modeSelectConfig"])
            if not roots:
                roots.append(cfg)
        models = _collect_office_models(roots)
        if models:
            return models

    # 2. 旧版 SSR 结构兼容：modeSelectData
    for obj in _iter_json_values(html, "modeSelectData", (dict,)):
        found_any_key = True
        models = _collect_office_models([obj.get("menuConfV2") or obj])
        if models:
            return models

    # 3. 兜底：直接查找 menu_item_list 数组
    for arr in _iter_json_values(html, "menu_item_list", (list,)):
        found_any_key = True
        models = _collect_office_models([arr])
        if models:
            return models

    if found_any_key:
        raise RuntimeError("豆包页面包含模型菜单字段但未解析到工作模式模型（SSR 可能未完成水合，请重试）")
    raise RuntimeError("未在豆包页面中找到 modeModelMenu / modeSelectData / menu_item_list（页面结构可能已变更或 Cookie 已失效）")


def sync_upstream_models() -> dict:
    cookie = _pick_cookie()
    attempts = [cookie, cookie, ""] if cookie else ["", "", ""]
    models: list[dict] = []
    last_err: Exception | None = None
    for idx, ck in enumerate(attempts):
        try:
            html = _fetch_chat_html(ck)
            models = _parse_office_models(html)
            if models:
                break
        except Exception as exc:
            last_err = exc
            if idx + 1 >= len(attempts):
                raise
    if not models:
        if last_err is not None:
            raise last_err
        raise RuntimeError("上游未返回任何豆包工作模型，保留原有配置")

    def _mutate(cfg: dict) -> tuple[list[str], list[str]]:
        old_models = list(cfg.get("models") or [])
        new_models: list[str] = []
        aliases = dict(cfg.get("model_aliases") or {})
        params = dict(cfg.get("model_params") or {})

        for m in models:
            mid = m["id"]
            if mid not in new_models:
                new_models.append(mid)
            aliases[mid] = m["key"]
            # Also allow calling by raw upstream key or display-like aliases
            aliases[m["key"]] = m["key"]
            prev_p = dict(params.get(mid) or {})
            prev_p.update({
                "display": m["display"],
                "item_id": m["item_id"],
                "memory_profile": m["memory_profile"],
                "total_window_size": m["total_window_size"],
                "ratio": m["ratio"],
                "reasoning_levels": m["reasoning_levels"],
                "default_effort": m["default_effort"],
            })
            params[mid] = prev_p

        cfg["models"] = new_models
        cfg["model_aliases"] = aliases
        cfg["model_params"] = params
        if new_models and cfg.get("default_model") not in new_models:
            cfg["default_model"] = "deepseek-v4-flash" if "deepseek-v4-flash" in new_models else new_models[0]
        return old_models, new_models

    old_models, new_models = core.update_config_json(_mutate)

    reload_res = core.gw_json("POST", "/admin/reload-models")
    if isinstance(reload_res, dict) and reload_res.get("error"):
        err = reload_res["error"]
        msg = err.get("message") if isinstance(err, dict) else str(err)
        raise RuntimeError(f"模型已写入配置，但网关热重载失败：{msg}")
    added = [x for x in new_models if x not in old_models]
    removed = [x for x in old_models if x not in new_models]
    return {
        "ok": True,
        "total": len(new_models),
        "added": added,
        "removed": removed,
        "models": new_models,
        "reload": reload_res,
    }
