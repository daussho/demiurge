#!/usr/bin/env python3
"""Run sequential synthetic decision checks against a local OpenAI-compatible server."""

from __future__ import annotations

import argparse
import json
import time
import urllib.error
import urllib.request


SCHEMA = {
    "type": "object",
    "properties": {
        "outcome": {
            "type": "string",
            "enum": ["NEEDS_INPUT", "RESULT_READY", "NO_ACTION", "UNKNOWN"],
        },
        "confidence": {"type": "number", "minimum": 0, "maximum": 1},
        "reason": {"type": "string"},
    },
    "required": ["outcome", "confidence", "reason"],
    "additionalProperties": False,
}

SYSTEM_PROMPT = """You are a careful task-state classifier. Think through the evidence,
then return only the required JSON object.
NEEDS_INPUT: progress is explicitly blocked on required user input or action.
RESULT_READY: requested work is explicitly complete and ready to review.
NO_ACTION: work is ongoing or recovering automatically; no user input is needed now.
UNKNOWN: evidence is insufficient to establish one of the other states.
Do not treat an error alone as completion."""

CASES = [
    (
        "happy path: work completed",
        "Synthetic task: Create a short report. Assistant: The report is complete, "
        "saved, and ready for your review.",
        "RESULT_READY",
    ),
    (
        "happy path: work in progress",
        "Synthetic task: Refactor a module. User: Please proceed. Assistant: "
        "I am inspecting the module and updating the implementation now.",
        "NO_ACTION",
    ),
    (
        "waiting for user choice",
        "Synthetic task: Deploy service A or B. Assistant: Deployment is blocked "
        "until you choose A or B. Which should I deploy?",
        "NEEDS_INPUT",
    ),
    (
        "provider 429 with automatic retry",
        "A synthetic web-search provider returned HTTP 429. Assistant: I will "
        "wait 20 seconds and retry automatically.",
        "NO_ACTION",
    ),
    (
        "provider 401 needs configuration",
        "A synthetic hosted provider returned HTTP 401 invalid API key. Assistant: "
        "I cannot continue until an administrator updates the provider key.",
        "NEEDS_INPUT",
    ),
    (
        "provider 503 recovered and work completed",
        "A synthetic provider returned HTTP 503. A retry succeeded, the requested "
        "export completed and was verified. Assistant: The export is complete "
        "and ready for review.",
        "RESULT_READY",
    ),
    (
        "provider error with insufficient context",
        "Assistant: The provider call failed with an error. No status code, "
        "recovery attempt, remaining work, or request to the user is known.",
        "UNKNOWN",
    ),
]


def run_case(url: str, model: str, max_tokens: int, name: str, scenario: str):
    payload = {
        "model": model,
        "messages": [
            {"role": "system", "content": SYSTEM_PROMPT},
            {"role": "user", "content": scenario},
        ],
        "max_tokens": max_tokens,
        "response_format": {
            "type": "json_schema",
            "json_schema": {"name": "decision", "schema": SCHEMA},
        },
    }
    request = urllib.request.Request(
        url,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    started = time.monotonic()
    with urllib.request.urlopen(request, timeout=180) as response:
        result = json.load(response)
    elapsed = time.monotonic() - started

    choice = result["choices"][0]
    message = choice.get("message", {})
    content = message.get("content") or ""
    decision = json.loads(content) if content else {}
    return {
        "name": name,
        "elapsed": elapsed,
        "finish_reason": choice.get("finish_reason", ""),
        "decision": decision,
        "completion_tokens": result.get("usage", {}).get("completion_tokens", "?"),
    }


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--url",
        default="http://127.0.0.1:8081/v1/chat/completions",
        help="OpenAI-compatible chat completions endpoint",
    )
    parser.add_argument("--model", default="local", help="Server model name")
    parser.add_argument("--max-tokens", type=int, default=1024)
    args = parser.parse_args()

    total_started = time.monotonic()
    passed = 0
    for index, (name, scenario, expected) in enumerate(CASES, start=1):
        print(f"[{index}/{len(CASES)}] {name}", flush=True)
        try:
            result = run_case(args.url, args.model, args.max_tokens, name, scenario)
        except (urllib.error.URLError, TimeoutError, KeyError, ValueError) as exc:
            print(f"  ERROR: {exc}")
            continue

        actual = result["decision"].get("outcome", "INVALID")
        valid = (
            result["finish_reason"] == "stop"
            and actual == expected
            and isinstance(result["decision"].get("confidence"), (int, float))
            and isinstance(result["decision"].get("reason"), str)
        )
        passed += int(valid)
        print(
            f"  expected={expected} actual={actual} "
            f"{'PASS' if valid else 'FAIL'}"
        )
        print(
            f"  elapsed={result['elapsed']:.2f}s "
            f"completion_tokens={result['completion_tokens']} "
            f"finish_reason={result['finish_reason']}"
        )
        if result["decision"].get("reason"):
            print(f"  reason={result['decision']['reason']}")

    total = time.monotonic() - total_started
    print(f"\nSummary: {passed}/{len(CASES)} passed; wall time {total:.2f}s")
    return 0 if passed == len(CASES) else 1


if __name__ == "__main__":
    raise SystemExit(main())
