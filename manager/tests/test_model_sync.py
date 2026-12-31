"""Unit tests for manager.app.model_sync SSR parsing and sync retry."""
from __future__ import annotations

import json
import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from app import model_sync  # noqa: E402


def _wrap_html(payload: dict) -> str:
    return f"<html><script>window.__SSR__ = {json.dumps(payload, ensure_ascii=False)};</script></html>"


class ModelSyncTests(unittest.TestCase):
    def test_parse_new_mode_model_menu_merges_multiplier_and_tags(self):
        payload = {
            "modeModelMenu": {
                "request": {"page_scene": "web_conversation"},
                "config": {
                    "menuConfV2": {
                        "model_list": {
                            "item_list": [
                                {
                                    "item_id": 10002,
                                    "model_item_key": "auto_tier_fast",
                                    "name": "较快",
                                    "multiplier": {"text": "0.01x"},
                                    "conversation_mode_list": ["office", "creation"],
                                },
                                {
                                    "item_id": 10001,
                                    "model_item_key": "seed-2-2-preview",
                                    "name": "豆包 2.2 Turbo",
                                    "multiplier": {"text": "0.05x"},
                                    "tag_list": [{"text": "限时优惠"}],
                                    "model_extra_params": {"memory_profile": "256k", "total_window_size": "256000"},
                                    "conversation_mode_list": ["office", "creation"],
                                    "reasoning_effort_config": {
                                        "default_level": 5,
                                        "option_list": [{"level": 3, "name": "低"}, {"level": 5, "name": "高"}],
                                    },
                                },
                                {
                                    "item_id": 10001,
                                    "model_item_key": "person-deepseek-v4-1-flash-261017",
                                    "name": "DeepSeek V4.1 Flash",
                                    "multiplier": {"text": "0.01x"},
                                    "tag_list": [{"text": "1214 更新"}],
                                    "model_extra_params": {"memory_profile": "300k_230", "total_window_size": "300000"},
                                    "conversation_mode_list": ["office"],
                                    "reasoning_effort_config": {
                                        "default_level": 5,
                                        "option_list": [
                                            {"level": 3, "name": "低"},
                                            {"level": 5, "name": "高"},
                                            {"level": 7, "name": "最高"},
                                        ],
                                    },
                                },
                                {
                                    "item_id": 10001,
                                    "model_item_key": "person-minimax-m4-highspeed",
                                    "name": "MiniMax M4 高速",
                                    "multiplier": {"text": "0.76x"},
                                    "model_extra_params": {"memory_profile": "300k_230", "total_window_size": "300000"},
                                    "conversation_mode_list": ["office"],
                                },
                                {
                                    "item_id": 0,
                                    "model_item_key": "0",
                                    "name": "快速",
                                    "conversation_mode_list": ["chat", "creation"],
                                },
                                {
                                    "item_id": 3,
                                    "model_item_key": "3",
                                    "name": "专家",
                                    "conversation_mode_list": ["chat"],
                                },
                            ]
                        }
                    },
                    "modeSelectConfig": {
                        "menu_item_list": [
                            {
                                "item_id": 10001,
                                "model_item_key": "seed-2-2-preview",
                                "name": "豆包 2.2 Turbo",
                                "tag_list": [{"text": "限时优惠"}],
                                "conversation_mode_list": ["office"],
                            },
                            {
                                "item_id": 10001,
                                "model_item_key": "seed-pro-60b",
                                "name": "豆包 2.1 Pro",
                                "tag_list": [{"text": "即将下线"}],
                                "conversation_mode_list": ["office"],
                            },
                            {
                                "item_id": 10001,
                                "model_item_key": "person-kimi-k3-2-flash",
                                "name": "Kimi K3.2 Flash",
                                "tag_list": [{"text": "新上线"}],
                                "model_extra_params": {"memory_profile": "300k_230", "total_window_size": "300000"},
                                "conversation_mode_list": ["office"],
                            },
                            {
                                "item_id": 10002,
                                "model_item_key": "auto_tier_auto",
                                "name": "自动",
                                "conversation_mode_list": ["office"],
                            },
                        ]
                    },
                },
            }
        }
        models = model_sync._parse_office_models(_wrap_html(payload))
        by_id = {m["id"]: m for m in models}

        self.assertEqual(
            set(by_id.keys()),
            {
                "auto-tier-fast",
                "doubao-2.2-turbo",
                "deepseek-v4-flash",
                "minimax-m4-fast",
                "doubao-2.1-pro",
                "kimi-k3.2-flash",
                "auto",
            },
        )
        # multiplier must NOT be overwritten by modeSelectConfig tag-only item
        self.assertEqual(by_id["doubao-2.2-turbo"]["ratio"], "0.05x · 限时优惠")
        self.assertEqual(by_id["doubao-2.2-turbo"]["reasoning_levels"], ["低", "高"])
        self.assertEqual(by_id["doubao-2.2-turbo"]["default_effort"], "高")
        self.assertEqual(by_id["deepseek-v4-flash"]["ratio"], "0.01x · 1214 更新")
        self.assertEqual(by_id["doubao-2.1-pro"]["ratio"], "即将下线")
        self.assertEqual(by_id["kimi-k3.2-flash"]["ratio"], "新上线")
        self.assertEqual(by_id["auto-tier-fast"]["ratio"], "0.01x")

    def test_parse_mode_select_config_only(self):
        payload = {
            "modeModelMenu": {
                "config": {
                    "modeSelectConfig": {
                        "menu_item_list": [
                            {
                                "item_id": 10001,
                                "model_item_key": "person-qwen4-max",
                                "name": "Qwen 4 Max",
                                "conversation_mode_list": ["office"],
                            }
                        ]
                    }
                }
            }
        }
        models = model_sync._parse_office_models(_wrap_html(payload))
        self.assertEqual([m["id"] for m in models], ["qwen-4-max"])

    def test_parse_direct_menu_item_list_fallback(self):
        payload = {
            "menu_item_list": [
                {
                    "item_id": 10001,
                    "model_item_key": "person-step-5",
                    "name": "Step 5",
                    "conversation_mode_list": ["office"],
                }
            ]
        }
        models = model_sync._parse_office_models(_wrap_html(payload))
        self.assertEqual([m["id"] for m in models], ["step-5"])

    def test_parse_legacy_mode_select_data(self):
        payload = {
            "modeSelectData": {
                "menuConfV2": {
                    "mode_list": [
                        {
                            "item_id": 10001,
                            "model_item_key": "person-deepseek-v4-1-flash-261017",
                            "name": "DeepSeek V4.1 Flash",
                            "conversation_mode_list": ["office"],
                            "tag_list": [{"text": "限时 0.01x"}],
                        }
                    ]
                }
            }
        }
        models = model_sync._parse_office_models(_wrap_html(payload))
        self.assertEqual(len(models), 1)
        self.assertEqual(models[0]["id"], "deepseek-v4-flash")
        self.assertEqual(models[0]["ratio"], "限时 0.01x")

    def test_hydration_miss_raises_runtime_error(self):
        payload = {"modeModelMenu": {"request": {"page_scene": "web_conversation"}}}
        with self.assertRaises(RuntimeError) as ctx:
            model_sync._parse_office_models(_wrap_html(payload))
        self.assertIn("未解析到工作模式模型", str(ctx.exception))

    def test_sync_retries_hydration_miss_and_preserves_disabled_flag(self):
        miss_html = _wrap_html({"modeModelMenu": {"request": {"page_scene": "web_conversation"}}})
        good_html = _wrap_html(
            {
                "modeModelMenu": {
                    "config": {
                        "menuConfV2": {
                            "model_list": {
                                "item_list": [
                                    {
                                        "item_id": 10001,
                                        "model_item_key": "seed-2-2-preview",
                                        "name": "豆包 2.2 Turbo",
                                        "multiplier": {"text": "0.05x"},
                                        "conversation_mode_list": ["office"],
                                    },
                                    {
                                        "item_id": 10001,
                                        "model_item_key": "person-deepseek-v4-1-flash-261017",
                                        "name": "DeepSeek V4.1 Flash",
                                        "multiplier": {"text": "0.01x"},
                                        "conversation_mode_list": ["office"],
                                    },
                                ]
                            }
                        }
                    }
                }
            }
        )
        with tempfile.TemporaryDirectory() as td:
            cfg_path = Path(td) / "config.json"
            cfg_path.write_text(
                json.dumps(
                    {
                        "default_model": "old-model",
                        "models": ["old-model", "doubao-2.2-turbo"],
                        "model_aliases": {"old-model": "old-key"},
                        "model_params": {"doubao-2.2-turbo": {"enabled": False}},
                    },
                    ensure_ascii=False,
                ),
                encoding="utf-8",
            )
            with (
                mock.patch.dict(os.environ, {"DOUBAO2API_CONFIG": str(cfg_path)}),
                mock.patch.object(model_sync, "_pick_cookie", return_value="sessionid=abc"),
                mock.patch.object(model_sync, "_fetch_chat_html", side_effect=[miss_html, good_html]) as fetch_mock,
                mock.patch.object(model_sync.core, "gw_json", return_value={"ok": True, "total": 2}),
            ):
                res = model_sync.sync_upstream_models()

            self.assertEqual(fetch_mock.call_count, 2)
            self.assertTrue(res["ok"])
            self.assertEqual(res["total"], 2)
            self.assertEqual(res["added"], ["deepseek-v4-flash"])
            self.assertEqual(res["removed"], ["old-model"])

            saved = json.loads(cfg_path.read_text(encoding="utf-8"))
            self.assertEqual(saved["default_model"], "deepseek-v4-flash")
            self.assertIs(saved["model_params"]["doubao-2.2-turbo"]["enabled"], False)
            self.assertEqual(saved["model_params"]["doubao-2.2-turbo"]["ratio"], "0.05x")


if __name__ == "__main__":
    unittest.main()
